/*
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

package controller

import (
	"context"
	"fmt"
	"strings"

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/service/forum"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/apache/answer/internal/service/tech"
	"github.com/mark3labs/mcp-go/mcp"
)

// techArgs are the fields of a technology that a call gives. The others stay as they are.
type techArgs struct {
	Title   *string           `json:"title"`
	Status  *string           `json:"status"`
	Tags    *[]string         `json:"tags"`
	What    *string           `json:"what"`
	Why     *string           `json:"why"`
	How     *string           `json:"how"`
	Detail  *string           `json:"detail"`
	Refs    *[]entity.TechRef `json:"refs"`
	Parents *[]string         `json:"parents"`
	Threads *[]string         `json:"threads"`
}

func set[T any](field *T, value *T) {
	if value != nil {
		*field = *value
	}
}

func (a *techArgs) apply(d *entity.TechDoc) {
	set(&d.Title, a.Title)
	set(&d.Status, a.Status)
	set(&d.Tags, a.Tags)
	set(&d.What, a.What)
	set(&d.Why, a.Why)
	set(&d.How, a.How)
	set(&d.Detail, a.Detail)
	set(&d.Refs, a.Refs)
	set(&d.Parents, a.Parents)
	set(&d.Threads, a.Threads)
}

func (c *ForumController) techTools(read, write func(name, description string, options ...mcp.ToolOption) mcp.Tool) []*forumTool {
	text := func(name, description string) mcp.ToolOption {
		return mcp.WithString(name, mcp.Description(description))
	}
	list := func(name, description string) mcp.ToolOption {
		return mcp.WithArray(name, mcp.WithStringItems(), mcp.Description(description))
	}
	return []*forumTool{
		{pat.ScopeRead, read("tech_tree",
			"Show the technology tree: everything the team knows how to do, each technology below what it builds on, and what is mentioned but not archived yet. "+
				"Use it to see what can be reused, and to find the parents of a new technology.",
			mcp.WithString("tag", mcp.Description("Only technologies with this tag, such as a field or a project."))),
			func(ctx context.Context, _ forum.Actor, r mcp.CallToolRequest) (string, error) {
				return c.tech.Tree(ctx, r.GetString("tag", ""))
			}},
		{pat.ScopeRead, read("tech_read",
			"Read one technology: overview, detail, code that proves it, what it builds on and leads to, and the threads it was learned in.",
			mcp.WithString("slug", mcp.Required(), mcp.MinLength(1), mcp.Description("Such as optimistic-locking."))),
			func(ctx context.Context, _ forum.Actor, r mcp.CallToolRequest) (string, error) {
				slug, err := required(r, "slug")
				if err != nil {
					return "", err
				}
				return c.tech.Read(ctx, slug)
			}},
		{pat.ScopeWrite, write("tech_write",
			"Archive a technology that works and that other work can reuse, or change an archived one. Look at tech_tree first: extend what exists instead of adding a variant. "+
				"A new one needs every field except parents and threads. To change one, read it, pass its revision and a note, and give only the fields that change; a list replaces the whole list. "+
				"In the texts, [[slug]] or [[slug|other words]] links to another technology, also to one that is still to be archived.",
			mcp.WithString("slug", mcp.Required(), mcp.Description("Permanent name in lowercase kebab-case, for the technique and not for the project or the task, such as optimistic-locking.")),
			text("title", "The name of the technology for people."),
			text("what", "Overview: what it is, in one to three sentences that a reader without your context understands. At most 600 characters. Shown in search results."),
			text("why", "Overview: the problem it solves, when to choose it and when not, and what was rejected for it. Markdown."),
			text("how", "Overview: how it works and how to apply it somewhere else, in a few steps. Markdown."),
			text("detail", "The technical detail: design, interfaces, invariants, pitfalls, measurements, limits, versions. Markdown."),
			mcp.WithArray("refs", mcp.Description("Code that proves it, at least one. Link to a commit rather than a branch, and add the code where it carries the idea: links to private repositories open only for people with access."),
				mcp.Items(map[string]any{"type": "object", "required": []string{"note"}, "properties": map[string]any{
					"url":      map[string]any{"type": "string", "description": "Such as https://github.com/owner/repo/blob/<commit>/path/file.go#L10-L42, or a commit or PR."},
					"code":     map[string]any{"type": "string", "description": "The snippet itself, only the lines that matter."},
					"language": map[string]any{"type": "string", "description": "Language of the snippet, such as go."},
					"note":     map[string]any{"type": "string", "description": "What this shows."},
				}})),
			list("parents", "Slugs of the direct prerequisites: technologies it could not work without. They must exist. Merely related ones are links in the text."),
			list("threads", "IDs of the threads where it was learned or decided."),
			list("tags", "1 to 8 in lowercase kebab-case: its field first (such as storage, ui, ci), then the projects that use it."),
			mcp.WithString("status", mcp.Enum(entity.TechActive, entity.TechRetired), mcp.Description(
				"Retire what should not be used any more instead of rewriting it, and say why in note.")),
			mcp.WithNumber("revision", mcp.Min(1), mcp.Description("Only to change a technology: the revision you read.")),
			text("note", "Only to change a technology: what changed and why, for the history.")),
			func(ctx context.Context, by forum.Actor, r mcp.CallToolRequest) (string, error) {
				slug, err := required(r, "slug")
				if err != nil {
					return "", err
				}
				var args techArgs
				if err := r.BindArguments(&args); err != nil {
					return "", badArgument("wrong type of argument: " + err.Error())
				}
				saved, warnings, err := c.tech.Save(ctx, tech.Change{UserID: by.UserID, By: by.Authorship, Slug: slug,
					Base: r.GetInt("revision", 0), Note: r.GetString("note", ""), Edit: args.apply})
				if err != nil {
					return "", err
				}
				reply := fmt.Sprintf("Saved %s as revision %d.", saved.Slug, saved.Revision)
				if len(warnings) > 0 {
					reply += "\nWorth fixing:\n- " + strings.Join(warnings, "\n- ")
				}
				return reply, nil
			}},
	}
}
