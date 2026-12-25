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

package tech

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/pkg/converter"
	"github.com/apache/answer/pkg/uid"
	"github.com/segmentfault/pacman/errors"
	"github.com/segmentfault/pacman/log"
)

const maxMentions = 20

// around is what a technology is connected to.
type around struct {
	*tree
	tech *entity.Tech
	// threads it was learned in, and threads that mention it
	threads, mentionedIn []*schema.TechThread
	revisions            []*entity.TechRevision
	author               func(userID string, by entity.Authorship) *schema.UserBasicInfo
}

func (s *Service) around(ctx context.Context, slug string) (a *around, err error) {
	a = &around{}
	if a.tech, err = s.get(ctx, slug); err != nil {
		return nil, err
	}
	nodes, err := s.repo.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	a.tree = newTree(nodes)
	if a.revisions, err = s.repo.Revisions(ctx, a.tech.ID); err != nil {
		return nil, err
	}
	if a.threads, err = s.threadInfos(ctx, a.tech.Threads); err != nil {
		return nil, err
	}
	var mentions []string
	for _, text := range []string{"[[" + a.tech.Slug + "]]", "[[" + a.tech.Slug + "|"} {
		hits, err := s.threads.FindText(ctx, text, maxMentions)
		if err != nil {
			return nil, err
		}
		for _, hit := range hits {
			if id := uid.DeShortID(hit.QuestionID); !slices.Contains(mentions, id) && !slices.Contains(a.tech.Threads, id) &&
				slices.Contains(converter.WikiLinks(hit.Text), a.tech.Slug) {
				mentions = append(mentions, id)
			}
		}
	}
	if a.mentionedIn, err = s.threadInfos(ctx, mentions); err != nil {
		return nil, err
	}
	userIDs := []string{a.tech.UserID}
	for _, r := range a.revisions {
		userIDs = append(userIDs, r.UserID)
	}
	a.author, err = s.authors(ctx, userIDs)
	return a, err
}

func (s *Service) authors(ctx context.Context, userIDs []string) (func(string, entity.Authorship) *schema.UserBasicInfo, error) {
	slices.Sort(userIDs)
	users, err := s.users.BatchUserBasicInfoByID(ctx, slices.Compact(userIDs))
	return func(userID string, by entity.Authorship) *schema.UserBasicInfo { return users[userID].As(by) }, err
}

// threadInfos leaves out threads that were deleted or hidden.
func (s *Service) threadInfos(ctx context.Context, ids []string) ([]*schema.TechThread, error) {
	infos := []*schema.TechThread{}
	for _, id := range ids {
		question, err := s.thread(ctx, id)
		if err != nil {
			return nil, err
		}
		if question == nil {
			continue
		}
		state, err := s.states.Info(ctx, question)
		if err != nil {
			return nil, err
		}
		infos = append(infos, &schema.TechThread{ID: uid.DeShortID(id), Title: question.Title, Info: state})
	}
	return infos, nil
}

// doubtful reports whether later posts contradict what was learned in the thread.
func doubtful(t *schema.TechThread) bool {
	return t.Info.Trust == "disputed" || t.Info.Trust == "outdated"
}

// Nodes returns the whole tree for the web page.
func (s *Service) Nodes(ctx context.Context) ([]*schema.TechNode, error) {
	techs, err := s.repo.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	var userIDs []string
	for _, t := range techs {
		userIDs = append(userIDs, t.UserID)
	}
	author, err := s.authors(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	nodes := make([]*schema.TechNode, 0, len(techs))
	for _, t := range techs {
		nodes = append(nodes, &schema.TechNode{Slug: t.Slug, Title: t.Title, What: t.What, Status: t.Status, Tags: t.Tags,
			Parents: t.Parents, Links: t.Links, UpdatedAt: t.UpdatedAt.Unix(), Author: author(t.UserID, t.Authorship)})
	}
	return nodes, nil
}

func briefs(techs []*entity.Tech) []*schema.TechBrief {
	list := make([]*schema.TechBrief, 0, len(techs))
	for _, t := range techs {
		list = append(list, &schema.TechBrief{Slug: t.Slug, Title: t.Title, Status: t.Status})
	}
	return list
}

// InThread returns the technologies learned in a thread, for its web page.
func (s *Service) InThread(ctx context.Context, threadID string) ([]*schema.TechBrief, error) {
	techs, err := s.LearnedIn(ctx, threadID)
	return briefs(techs), err
}

// Detail returns a technology for its web page. An older revision has the text of its
// time, but is shown among the technologies and threads of today.
func (s *Service) Detail(ctx context.Context, req *schema.GetTechReq) (*schema.GetTechResp, error) {
	a, err := s.around(ctx, req.Slug)
	if err != nil {
		return nil, err
	}
	t := a.tech
	doc, number, written, author := t.TechDoc, t.Revision, t.UpdatedAt, a.author(t.UserID, t.Authorship)
	links := t.Links
	if req.Revision != 0 && req.Revision != t.Revision {
		old, exist, err := s.repo.Revision(ctx, t.ID, req.Revision)
		if err != nil {
			return nil, err
		}
		if !exist {
			return nil, errors.NotFound(reason.ObjectNotFound)
		}
		doc, number, written, author = old.Content, old.Revision, old.CreatedAt, a.author(old.UserID, old.Authorship)
		links = converter.WikiLinks(textOf(&doc))
	}
	resp := &schema.GetTechResp{
		Slug: t.Slug, Title: doc.Title, Status: doc.Status, Tags: doc.Tags,
		WhatHTML: converter.Markdown2HTML(doc.What), WhyHTML: converter.Markdown2HTML(doc.Why),
		HowHTML: converter.Markdown2HTML(doc.How), DetailHTML: converter.Markdown2HTML(doc.Detail),
		Revision: number, CreatedAt: t.CreatedAt.Unix(), UpdatedAt: written.Unix(), Author: author,
		Parents: briefs(a.find(doc.Parents)), Children: briefs(a.children[t.Slug]),
		Links: briefs(a.find(links)), Missing: []string{}, Backlinks: briefs(a.backlinks(t.Slug)),
		Threads: a.threads, MentionedIn: a.mentionedIn,
	}
	for _, slug := range links {
		if a.bySlug[slug] == nil {
			resp.Missing = append(resp.Missing, slug)
		}
	}
	for _, r := range doc.Refs {
		info := &schema.TechRefInfo{Note: r.Note}
		if r.URL != "" {
			l := parseLink(r.URL)
			info.URL, info.Label, info.At, info.Pinned = r.URL, l.label, l.at, l.pinned
		}
		if r.Code != "" {
			info.CodeHTML = converter.Markdown2HTML(fence(r.Code, r.Language))
		}
		resp.Refs = append(resp.Refs, info)
	}
	for _, r := range a.revisions {
		resp.Revisions = append(resp.Revisions, &schema.TechRevisionInfo{Revision: r.Revision, Note: r.Note,
			CreatedAt: r.CreatedAt.Unix(), Author: a.author(r.UserID, r.Authorship)})
	}
	return resp, nil
}

// fence puts code into a Markdown block that the code itself cannot close.
func fence(code, language string) string {
	marks := "```"
	for strings.Contains(code, marks) {
		marks += "`"
	}
	return marks + language + "\n" + code + "\n" + marks
}

func (s *Service) link(ctx context.Context, slug string) string {
	general, err := s.siteInfo.GetSiteGeneral(ctx)
	if err != nil {
		log.Error(err)
		return ""
	}
	return strings.TrimRight(general.SiteUrl, "/") + converter.TechPath + slug
}

func nameOf(author *schema.UserBasicInfo) string {
	if author == nil {
		return "user"
	}
	return author.Authorship.Name("user " + author.Username)
}

// Read returns a technology as Markdown for agents.
func (s *Service) Read(ctx context.Context, slug string) (string, error) {
	a, err := s.around(ctx, slug)
	if err != nil {
		return "", err
	}
	t := a.tech
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\ntech: %s · %s · revision %d · %s · %s\ntags: %s\nlink: %s\n", t.Title, t.Slug, t.Status, t.Revision,
		t.UpdatedAt.UTC().Format(time.DateOnly), nameOf(a.author(t.UserID, t.Authorship)), strings.Join(t.Tags, ", "), s.link(ctx, t.Slug))
	if t.Status == entity.TechRetired {
		b.WriteString("\nRETIRED: do not use it for new work. The history below says why.\n")
	}
	for _, thread := range a.threads {
		if doubtful(thread) {
			fmt.Fprintf(&b, "\nCHECK FIRST: the answer in thread %s, where this was learned, is now %s.\n", thread.ID, strings.ToUpper(thread.Info.Trust))
		}
	}
	list := func(title string, techs []*entity.Tech) {
		if len(techs) > 0 {
			fmt.Fprintf(&b, "\n%s:\n", title)
			for _, n := range techs {
				b.WriteString("- " + line(n) + "\n")
			}
		}
	}
	threads := func(title string, threads []*schema.TechThread) {
		if len(threads) > 0 {
			fmt.Fprintf(&b, "\n%s:\n", title)
			for _, thread := range threads {
				state := thread.Info.Status
				if thread.Info.Trust != "" {
					state += ", " + thread.Info.Trust
				}
				fmt.Fprintf(&b, "- thread %s: %s (%s)\n", thread.ID, thread.Title, state)
			}
		}
	}
	list("Builds on", a.find(t.Parents))
	list("Leads to", a.children[t.Slug])
	fmt.Fprintf(&b, "\n## Overview\n\n### What\n\n%s\n\n### Why\n\n%s\n\n### How\n\n%s\n\n## Detail\n\n%s\n\n## Refs\n", t.What, t.Why, t.How, t.Detail)
	for i, r := range t.Refs {
		fmt.Fprintf(&b, "\n%d. %s\n", i+1, r.Note)
		if r.URL != "" {
			fmt.Fprintf(&b, "%s\n", r.URL)
		}
		if r.Code != "" {
			fmt.Fprintf(&b, "%s\n", fence(r.Code, r.Language))
		}
	}
	b.WriteString("\n## Around it\n")
	threads("Learned in", a.threads)
	list("Mentions", a.find(t.Links))
	list("Mentioned by", a.backlinks(t.Slug))
	threads("Mentioned in", a.mentionedIn)
	b.WriteString("\nHistory:\n")
	for _, r := range a.revisions {
		note := r.Note
		if note == "" {
			note = "archived"
		}
		fmt.Fprintf(&b, "- revision %d · %s · %s · %s\n", r.Revision, r.CreatedAt.UTC().Format(time.DateOnly), nameOf(a.author(r.UserID, r.Authorship)), note)
	}
	return b.String(), nil
}

// Tree returns the outline of the tree, or the technologies with a tag.
func (s *Service) Tree(ctx context.Context, tag string) (string, error) {
	nodes, err := s.repo.Nodes(ctx)
	if err != nil {
		return "", err
	}
	if len(nodes) == 0 {
		return "The tree is empty. Archive the first technology with tech_write.", nil
	}
	t := newTree(nodes)
	var b strings.Builder
	if tag = strings.ToLower(strings.TrimSpace(tag)); tag != "" {
		for _, n := range nodes {
			if slices.Contains(n.Tags, tag) {
				fmt.Fprintf(&b, "- %s", line(n))
				if len(n.Parents) > 0 {
					fmt.Fprintf(&b, " (builds on %s)", strings.Join(n.Parents, ", "))
				}
				b.WriteString("\n")
			}
		}
		if b.Len() == 0 {
			return "No technology has the tag " + tag + ".", nil
		}
		return b.String(), nil
	}
	fmt.Fprintf(&b, "%d technologies, each below what it builds on.\n\n%s", len(nodes), t.outline())
	if slugs, by := t.missing(); len(slugs) > 0 {
		b.WriteString("\nMentioned but not archived yet:\n")
		for _, slug := range slugs {
			fmt.Fprintf(&b, "- %s (in %s)\n", slug, strings.Join(by[slug], ", "))
		}
	}
	return b.String(), nil
}

// BySlug returns the technologies that exist among the slugs.
func (s *Service) BySlug(ctx context.Context, slugs []string) (map[string]*entity.Tech, error) {
	found := make(map[string]*entity.Tech)
	if len(slugs) == 0 {
		return found, nil
	}
	nodes, err := s.repo.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	for _, n := range nodes {
		if slices.Contains(slugs, n.Slug) {
			found[n.Slug] = n
		}
	}
	return found, nil
}

// HasTag reports whether any technology has the tag.
func (s *Service) HasTag(ctx context.Context, tag string) (bool, error) {
	nodes, err := s.repo.Nodes(ctx)
	return slices.ContainsFunc(nodes, func(n *entity.Tech) bool { return slices.Contains(n.Tags, strings.ToLower(tag)) }), err
}

// Hit is a technology that contains a searched text.
type Hit struct {
	Tech *entity.Tech
	Text string // the part that contains it
}

// Exact finds technologies that contain a text literally, whatever its case.
func (s *Service) Exact(ctx context.Context, text string, limit int) (hits []Hit, err error) {
	techs, err := s.repo.All(ctx)
	if err != nil {
		return nil, err
	}
	text = strings.ToLower(text)
	for _, t := range techs {
		parts := []string{t.What, t.Why, t.How, t.Detail}
		for _, r := range t.Refs {
			parts = append(parts, r.Note, r.URL, r.Code)
		}
		if strings.Contains(strings.ToLower(t.Slug+"\n"+t.Title), text) {
			hits = append(hits, Hit{t, t.What})
		} else if i := slices.IndexFunc(parts, func(p string) bool { return strings.Contains(strings.ToLower(p), text) }); i >= 0 {
			hits = append(hits, Hit{t, parts[i]})
		}
		if len(hits) == limit {
			break
		}
	}
	return hits, nil
}
