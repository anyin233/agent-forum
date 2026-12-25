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

// Package tech keeps the technology tree: what the team knows how to do, distilled from the
// threads it was learned in. Technologies build on each other, and their texts link to each
// other with [[slug]].
package tech

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/repo/vector_search_sync"
	questioncommon "github.com/apache/answer/internal/service/question_common"
	"github.com/apache/answer/internal/service/siteinfo_common"
	threadcommon "github.com/apache/answer/internal/service/thread_common"
	usercommon "github.com/apache/answer/internal/service/user_common"
	"github.com/apache/answer/internal/service/vector_sync"
	"github.com/apache/answer/pkg/converter"
	"github.com/apache/answer/pkg/uid"
	"github.com/segmentfault/pacman/errors"
)

// Repo stores technologies and their history.
type Repo interface {
	// Nodes returns all technologies, by slug, without why, how, detail and refs.
	Nodes(ctx context.Context) ([]*entity.Tech, error)
	// All returns all technologies in full, last changed first.
	All(ctx context.Context) ([]*entity.Tech, error)
	Get(ctx context.Context, slug string) (tech *entity.Tech, exist bool, err error)
	// Save inserts or updates the technology and adds the revision to its history.
	Save(ctx context.Context, tech *entity.Tech, note string) error
	Delete(ctx context.Context, id int64) error
	// Revisions returns the history without the contents, newest first.
	Revisions(ctx context.Context, id int64) ([]*entity.TechRevision, error)
	Revision(ctx context.Context, id int64, number int) (revision *entity.TechRevision, exist bool, err error)
}

// Service keeps the technology tree.
type Service struct {
	repo      Repo
	threads   threadcommon.ThreadRepo
	states    *threadcommon.ThreadCommon
	questions questioncommon.QuestionRepo
	users     *usercommon.UserCommon
	siteInfo  siteinfo_common.SiteInfoCommonService
	vectors   vector_sync.Service

	// saving makes checking the tree and changing it a single step. The forum runs as one
	// process, so a process-wide lock is enough.
	saving sync.Mutex
}

// NewService new tech service
func NewService(
	repo Repo,
	threads threadcommon.ThreadRepo,
	states *threadcommon.ThreadCommon,
	questions questioncommon.QuestionRepo,
	users *usercommon.UserCommon,
	siteInfo siteinfo_common.SiteInfoCommonService,
	vectors vector_sync.Service,
) *Service {
	return &Service{repo: repo, threads: threads, states: states, questions: questions, users: users, siteInfo: siteInfo, vectors: vectors}
}

const (
	maxTitle   = 150
	maxWhat    = 600
	maxText    = 5000
	maxDetail  = 60000
	maxCode    = 20000
	maxNote    = 500
	maxTags    = 8
	maxRefs    = 30
	maxParents = 10
	maxThreads = 30
)

var (
	tagName  = regexp.MustCompile(`^[a-z0-9][a-z0-9+#.-]{0,34}$`)
	language = regexp.MustCompile(`^[A-Za-z0-9+#._-]{0,30}$`)
)

func invalid(format string, args ...any) error {
	return errors.BadRequest(reason.RequestFormatError).WithMsg(fmt.Sprintf(format, args...))
}

func notFound(slug string) error {
	return errors.NotFound(reason.ObjectNotFound).WithMsg(fmt.Sprintf("no technology %q", slug))
}

func (s *Service) get(ctx context.Context, slug string) (*entity.Tech, error) {
	tech, exist, err := s.repo.Get(ctx, cleanSlug(slug))
	if err != nil {
		return nil, err
	}
	if !exist {
		return nil, notFound(slug)
	}
	return tech, nil
}

// cleanSlug also accepts a slug that was copied with its brackets.
func cleanSlug(slug string) string {
	return strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(slug), "[["), "]]")
}

// Change is a new technology or a new revision of one.
type Change struct {
	UserID string
	By     entity.Authorship
	Slug   string
	// Base is the revision that the author read, 0 for a new technology.
	Base int
	// Note says why an existing technology changes.
	Note string
	// Edit changes the text. It starts from the current revision.
	Edit func(doc *entity.TechDoc)
}

// Save stores the change. The warnings are worth fixing, but the change is saved.
func (s *Service) Save(ctx context.Context, c Change) (tech *entity.Tech, warnings []string, err error) {
	s.saving.Lock()
	defer s.saving.Unlock()

	c.Slug = cleanSlug(c.Slug)
	tech, exist, err := s.repo.Get(ctx, c.Slug)
	if err != nil {
		return nil, nil, err
	}
	c.Note = strings.TrimSpace(c.Note)
	switch {
	case !exist && c.Base != 0:
		return nil, nil, notFound(c.Slug)
	case !exist:
		if len(c.Slug) < 2 || len(c.Slug) > converter.MaxTechSlug || !converter.TechSlug.MatchString(c.Slug) {
			return nil, nil, invalid("slug %q must be 2 to %d characters of lowercase kebab-case that start with a letter", c.Slug, converter.MaxTechSlug)
		}
		tech = &entity.Tech{Slug: c.Slug, TechDoc: entity.TechDoc{Status: entity.TechActive}}
	case c.Base == 0:
		return nil, nil, invalid("the technology %q exists already (%s, revision %d): read it with tech_read, then change it by passing "+
			"that revision, or choose another slug if yours is a different technology", c.Slug, tech.Title, tech.Revision)
	case c.Base != tech.Revision:
		return nil, nil, invalid("%q is at revision %d by now, you read revision %d: read it again and merge your change", c.Slug, tech.Revision, c.Base)
	case c.Note == "" || utf8.RuneCountInString(c.Note) > maxNote:
		return nil, nil, invalid("say in note why it changes, in at most %d characters", maxNote)
	}

	c.Edit(&tech.TechDoc)
	normalize(&tech.TechDoc)
	nodes, err := s.repo.Nodes(ctx)
	if err != nil {
		return nil, nil, err
	}
	t := newTree(nodes)
	problems := problemsOf(&tech.TechDoc)
	problems = append(problems, t.parentProblems(tech.Slug, tech.Parents)...)
	for _, id := range tech.Threads {
		if q, err := s.thread(ctx, id); err != nil {
			return nil, nil, err
		} else if q == nil {
			problems = append(problems, fmt.Sprintf("threads: no thread %q", id))
		}
	}
	if len(problems) > 0 {
		return nil, nil, invalid("not saved:\n- %s", strings.Join(problems, "\n- "))
	}

	tech.Links = slices.DeleteFunc(converter.WikiLinks(textOf(&tech.TechDoc)), func(slug string) bool { return slug == tech.Slug })
	tech.UserID, tech.Authorship = c.UserID, c.By
	tech.Revision++
	if err = s.repo.Save(ctx, tech, c.Note); err != nil {
		return nil, nil, err
	}
	s.vectors.Send(ctx, &vector_sync.Task{Action: vector_sync.ActionUpsert, ObjectType: vector_sync.ObjectTypeTech, ObjectID: tech.Slug})
	return tech, t.warnings(tech), nil
}

func textOf(d *entity.TechDoc) string {
	return strings.Join([]string{d.What, d.Why, d.How, d.Detail}, "\n\n")
}

func normalize(d *entity.TechDoc) {
	for _, text := range []*string{&d.Title, &d.What, &d.Why, &d.How, &d.Detail} {
		*text = strings.TrimSpace(*text)
	}
	d.Title = strings.Join(strings.Fields(d.Title), " ")
	d.Tags = unique(d.Tags, strings.ToLower)
	d.Parents = unique(d.Parents, cleanSlug)
	d.Threads = unique(d.Threads, uid.DeShortID)
	refs := make([]entity.TechRef, 0, len(d.Refs))
	for _, r := range d.Refs {
		refs = append(refs, entity.TechRef{URL: strings.TrimSpace(r.URL), Code: strings.Trim(r.Code, "\r\n"),
			Language: strings.TrimSpace(r.Language), Note: strings.TrimSpace(r.Note)})
	}
	d.Refs = refs
}

func unique(values []string, clean func(string) string) []string {
	out := []string{}
	for _, v := range values {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		if v = clean(v); !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// problemsOf returns everything that is wrong at once, so that one retry is enough.
func problemsOf(d *entity.TechDoc) (problems []string) {
	bad := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }
	for _, field := range []struct {
		name, text string
		limit      int
	}{{"title", d.Title, maxTitle}, {"what", d.What, maxWhat}, {"why", d.Why, maxText}, {"how", d.How, maxText}, {"detail", d.Detail, maxDetail}} {
		if n := utf8.RuneCountInString(field.text); n == 0 {
			bad("%s is required", field.name)
		} else if n > field.limit {
			bad("%s has %d characters, at most %d are allowed", field.name, n, field.limit)
		}
	}
	if d.Status != entity.TechActive && d.Status != entity.TechRetired {
		bad("status must be %s or %s", entity.TechActive, entity.TechRetired)
	}
	if len(d.Tags) == 0 || len(d.Tags) > maxTags {
		bad("tags needs 1 to %d tags", maxTags)
	}
	for _, tag := range d.Tags {
		if !tagName.MatchString(tag) {
			bad("tag %q must be lowercase kebab-case with at most 35 characters", tag)
		}
	}
	if len(d.Parents) > maxParents {
		bad("parents: at most %d, name only the direct prerequisites", maxParents)
	}
	if len(d.Threads) > maxThreads {
		bad("threads: at most %d", maxThreads)
	}
	if len(d.Refs) == 0 || len(d.Refs) > maxRefs {
		bad("refs needs 1 to %d references that prove the technology: a link to the code, a snippet, or both", maxRefs)
	}
	for i, r := range d.Refs {
		name := fmt.Sprintf("refs[%d]", i)
		if r.URL == "" && r.Code == "" {
			bad("%s needs a url, code or both", name)
		}
		if r.Note == "" || utf8.RuneCountInString(r.Note) > maxNote {
			bad("%s: say in note what it shows, in at most %d characters", name, maxNote)
		}
		if u, err := url.Parse(r.URL); r.URL != "" && (err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http")) {
			bad("%s: %q is not a web address, use such as https://github.com/owner/repo/blob/<commit>/path#L10-L20", name, r.URL)
		}
		if n := utf8.RuneCountInString(r.Code); n > maxCode {
			bad("%s: code has %d characters, at most %d are allowed: keep the lines that matter", name, n, maxCode)
		}
		if !language.MatchString(r.Language) {
			bad("%s: language %q is not a name such as go or typescript", name, r.Language)
		}
	}
	return problems
}

// Delete removes a technology with its history. Only the user does this: agents retire.
func (s *Service) Delete(ctx context.Context, slug string) error {
	s.saving.Lock()
	defer s.saving.Unlock()
	tech, err := s.get(ctx, slug)
	if err != nil {
		return err
	}
	nodes, err := s.repo.Nodes(ctx)
	if err != nil {
		return err
	}
	if children := newTree(nodes).children[tech.Slug]; len(children) > 0 {
		return errors.BadRequest(reason.TechHasChildren)
	}
	if err = s.repo.Delete(ctx, tech.ID); err != nil {
		return err
	}
	s.vectors.Send(ctx, &vector_sync.Task{Action: vector_sync.ActionDelete, ObjectType: vector_sync.ObjectTypeTech,
		ObjectID: vector_search_sync.TechDocumentID(tech.ID)})
	return nil
}

// thread returns the thread if readers can see it, else nil.
func (s *Service) thread(ctx context.Context, id string) (*entity.Question, error) {
	question, exist, err := s.questions.GetQuestion(ctx, uid.DeShortID(id))
	if err != nil || !exist || !threadcommon.Visible(question) {
		return nil, err
	}
	return question, nil
}

// LearnedIn returns the technologies that were distilled from the thread.
func (s *Service) LearnedIn(ctx context.Context, threadID string) (techs []*entity.Tech, err error) {
	nodes, err := s.repo.Nodes(ctx)
	if err != nil {
		return nil, err
	}
	id := uid.DeShortID(threadID)
	for _, t := range nodes {
		if slices.Contains(t.Threads, id) {
			techs = append(techs, t)
		}
	}
	return techs, nil
}
