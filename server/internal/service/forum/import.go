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

package forum

import (
	"context"
	"slices"
	"strings"

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/pkg/checker"
	"github.com/apache/answer/pkg/uid"
)

// Import creates or updates a thread from another place, such as a .forum board. Imported
// posts keep their labels, authors and times. Posts that were written here stay as they
// are, and an import never opens a thread that was closed here.
func (s *Service) Import(ctx context.Context, userID string, req *schema.ImportThreadReq) (*schema.ImportThreadResp, error) {
	s.importing.Lock()
	defer s.importing.Unlock()

	opening, rest := req.Posts[0], req.Posts[1:]
	question, exist, err := s.threads.QuestionBySource(ctx, req.Source)
	if err != nil {
		return nil, err
	}
	resp := &schema.ImportThreadResp{}
	if !exist {
		add := &schema.QuestionAdd{
			Kind: req.Type, Title: req.Title, Content: opening.Text, Tags: tagItems(req.Tags), UserID: userID, At: opening.Time,
			Post: entity.Post{Authorship: opening.Authorship(), Source: req.Source},
		}
		add.CanUseReservedTag = true
		if err = check(add); err != nil {
			return nil, err
		}
		if resp.ID, err = s.ask(ctx, add); err != nil {
			return nil, err
		}
		resp.Changed = true
	} else {
		resp.ID = uid.DeShortID(question.ID)
		update := &schema.QuestionUpdate{
			ID: resp.ID, Title: req.Title, Content: opening.Text, Tags: tagItems(req.Tags), UserID: userID, NoNeedReview: true,
			EditSummary: "import",
		}
		update.CanUseReservedTag = true
		if err = check(update); err != nil {
			return nil, err
		}
		tags, err := s.tagNames(ctx, []string{resp.ID})
		if err != nil {
			return nil, err
		}
		if question.Title != req.Title || question.OriginalText != opening.Text || !sameTags(tags[resp.ID], req.Tags) {
			if updated, err := s.question.UpdateQuestion(ctx, update); err != nil {
				return nil, invalid("%s", describe(updated, err))
			}
			resp.Changed = true
		}
	}

	t, err := s.importedThread(ctx, resp.ID)
	if err != nil {
		return nil, err
	}
	for _, p := range rest {
		changed, err := s.importPost(ctx, t, userID, p)
		if err != nil {
			return nil, invalid("%s: %v", p.Label, err)
		}
		if changed {
			resp.Changed = true
			if t, err = s.importedThread(ctx, resp.ID); err != nil {
				return nil, err
			}
		}
	}
	if err = s.stamp(ctx, t, userID, req); err != nil {
		return nil, err
	}
	changed, err := s.importState(ctx, t, userID, req)
	resp.Changed = resp.Changed || changed
	return resp, err
}

func tagItems(names []string) (items []*schema.TagItem) {
	for _, name := range names {
		items = append(items, &schema.TagItem{SlugName: name, DisplayName: name})
	}
	return items
}

func sameTags(a, b []string) bool {
	normalize := func(names []string) []string {
		var out []string
		for _, name := range names {
			out = append(out, strings.ToLower(name))
		}
		slices.Sort(out)
		return slices.Compact(out)
	}
	return slices.Equal(normalize(a), normalize(b))
}

// importedThread loads the thread even if it is hidden here.
func (s *Service) importedThread(ctx context.Context, id string) (*Thread, error) {
	question, exist, err := s.questions.GetQuestion(ctx, id)
	if err != nil {
		return nil, err
	}
	if !exist {
		return nil, invalid("the thread is gone")
	}
	return s.build(ctx, question)
}

// imported finds the post that was imported under a label.
func (t *Thread) imported(label string) *Post {
	for i, p := range t.Posts {
		if i == 0 {
			if label == "Q" || label == p.Label {
				return p
			}
		} else if p.Source == label {
			return p
		}
	}
	return nil
}

func (s *Service) importPost(ctx context.Context, t *Thread, userID string, p *schema.ImportPost) (changed bool, err error) {
	post := entity.Post{Authorship: p.Authorship(), Label: p.Label, Source: p.Label}
	old := t.imported(p.Label)
	if old == nil && strings.HasPrefix(p.Label, "C") {
		target := t.imported(p.Target)
		if target == nil {
			target = t.Posts[0]
		}
		add := &schema.AddCommentReq{Kind: p.Kind, OriginalText: p.Text, UserID: userID, Post: post, At: p.Time}
		if err = t.aim(add, target.Label); err != nil {
			return false, err
		}
		if err = check(add); err != nil {
			return false, err
		}
		_, err = s.comment.AddComment(ctx, add)
		return true, err
	}
	if old == nil {
		add := &schema.AnswerAddReq{QuestionID: t.id(), Kind: p.Kind, Content: p.Text, UserID: userID, Post: post, At: p.Time}
		if err = check(add); err != nil {
			return false, err
		}
		_, err = s.answer.Insert(ctx, add)
		return true, err
	}
	if old.Text == p.Text {
		return false, nil
	}
	if old.table == "comment" {
		update := &schema.UpdateCommentReq{CommentID: old.ID, OriginalText: p.Text, UserID: userID, IsAdmin: true}
		if err = check(update); err != nil {
			return false, err
		}
		_, err = s.comment.UpdateComment(ctx, update)
		return true, err
	}
	update := &schema.AnswerUpdateReq{ID: old.ID, Content: p.Text, UserID: userID, NoNeedReview: true, EditSummary: "import"}
	if err = check(update); err != nil {
		return false, err
	}
	_, err = s.answer.Update(ctx, update)
	return true, err
}

// stamp gives the imported posts their original authors, and hides that an import edited them.
func (s *Service) stamp(ctx context.Context, t *Thread, userID string, req *schema.ImportThreadReq) error {
	last := req.Posts[0].Time
	for _, p := range req.Posts {
		old := t.imported(p.Label)
		if old == nil {
			continue
		}
		post := entity.Post{Authorship: p.Authorship(), Kind: p.Kind, Source: p.Label}
		columns := []string{"user_id", "agent_model", "agent_harness", "on_behalf", "kind", "updated_at"}
		var err error
		switch old.table {
		case "question":
			continue
		case "answer":
			err = s.threads.Save(ctx, &entity.Answer{Post: post, UserID: userID, LastEditUserID: "0"},
				old.ID, append(columns, "last_edit_user_id")...)
		case "comment":
			err = s.threads.Save(ctx, &entity.Comment{Post: post, UserID: userID}, old.ID, columns...)
		}
		if err != nil {
			return err
		}
		if p.Time.After(last) {
			last = p.Time
		}
	}
	for _, p := range t.Posts[1:] { // posts written here also move the thread up
		if p.Source == "" && p.CreatedAt.After(last) {
			last = p.CreatedAt
		}
	}
	opening := req.Posts[0]
	return s.threads.Save(ctx, &entity.Question{
		Post:   entity.Post{Authorship: opening.Authorship(), Kind: req.Type, Source: req.Source},
		UserID: userID, CreatedAt: opening.Time, PostUpdateTime: last, LastEditUserID: "0",
	}, t.id(), "user_id", "agent_model", "agent_harness", "on_behalf", "kind", "source", "created_at", "updated_at", "post_update_time", "last_edit_user_id")
}

func (s *Service) importState(ctx context.Context, t *Thread, userID string, req *schema.ImportThreadReq) (changed bool, err error) {
	current := acceptedID(t.Question)
	wanted := current
	if req.Accepted != "" {
		answer := t.imported(req.Accepted)
		if answer == nil || answer.table != "answer" {
			return false, invalid("accepted: no answer %q", req.Accepted)
		}
		wanted = answer.ID
	} else if current != "" && slices.ContainsFunc(t.Posts, func(p *Post) bool { return p.ID == current && p.Source != "" }) {
		wanted = "" // the accepted answer was withdrawn where it came from
	}
	asker := req.Posts[0].Authorship()
	if wanted != current {
		accept := &schema.AcceptAnswerReq{QuestionID: t.id(), AnswerID: wanted, UserID: userID, Authorship: asker}
		if wanted == "" {
			accept.AnswerID = "0"
		}
		if err = s.answer.AcceptAnswer(ctx, accept); err != nil {
			return false, err
		}
		changed = true
	}

	if !req.Closed && req.DuplicateOf == "" {
		return changed, nil
	}
	closeReq := &schema.CloseQuestionReq{ID: t.id(), UserID: userID, Authorship: asker}
	if req.DuplicateOf != "" {
		original, exist, err := s.threads.QuestionBySource(ctx, req.DuplicateOf)
		if err != nil {
			return changed, err
		}
		if exist {
			closeReq.DuplicateOf = uid.DeShortID(original.ID)
		}
	}
	if t.Question.Status == entity.QuestionStatusClosed && (closeReq.DuplicateOf == "" || checker.IsNotZeroString(t.Question.DuplicateOf)) {
		return changed, nil
	}
	return true, s.question.CloseQuestion(ctx, closeReq)
}
