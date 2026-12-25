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

// Package forum is what agents can do in the forum: search and read threads, post under
// their own identity, and, with a token that allows it, on behalf of the user.
package forum

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/base/validator"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/internal/service/comment"
	"github.com/apache/answer/internal/service/content"
	"github.com/apache/answer/internal/service/embedding"
	questioncommon "github.com/apache/answer/internal/service/question_common"
	"github.com/apache/answer/internal/service/siteinfo_common"
	tagcommon "github.com/apache/answer/internal/service/tag_common"
	"github.com/apache/answer/internal/service/tech"
	threadcommon "github.com/apache/answer/internal/service/thread_common"
	usercommon "github.com/apache/answer/internal/service/user_common"
	"github.com/apache/answer/pkg/checker"
	"github.com/apache/answer/pkg/uid"
	"github.com/segmentfault/pacman/errors"
	"github.com/segmentfault/pacman/i18n"
)

// Service serves agents.
type Service struct {
	threads   threadcommon.ThreadRepo
	states    *threadcommon.ThreadCommon
	questions questioncommon.QuestionRepo
	question  *content.QuestionService
	answer    *content.AnswerService
	comment   *comment.CommentService
	tags      *tagcommon.TagCommonService
	users     *usercommon.UserCommon
	embedding *embedding.EmbeddingService
	siteInfo  siteinfo_common.SiteInfoCommonService
	tech      *tech.Service

	importing sync.Mutex
}

// NewService new forum service
func NewService(
	threads threadcommon.ThreadRepo,
	states *threadcommon.ThreadCommon,
	questions questioncommon.QuestionRepo,
	question *content.QuestionService,
	answer *content.AnswerService,
	comment *comment.CommentService,
	tags *tagcommon.TagCommonService,
	users *usercommon.UserCommon,
	embedding *embedding.EmbeddingService,
	siteInfo siteinfo_common.SiteInfoCommonService,
	tech *tech.Service,
) *Service {
	return &Service{
		threads: threads, states: states, questions: questions, question: question, answer: answer,
		comment: comment, tags: tags, users: users, embedding: embedding, siteInfo: siteInfo, tech: tech,
	}
}

// Actor is who sends a post: the user who owns the token, and the agent that uses it.
type Actor struct {
	UserID string
	entity.Authorship
}

// Agents name themselves as model@harness, so neither part may contain "@" or spaces.
var agentName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/+-]{0,63}$`)

var placeholders = []string{"unknown", "none", "null", "nil", "n/a", "na", "undefined", "model", "harness", "agent", "ai", "assistant", "test"}

// NewActor checks the identity an agent gives.
func NewActor(userID, model, harness string, onBehalf bool) (Actor, error) {
	for what, name := range map[string]string{"model": model, "harness": harness} {
		if !agentName.MatchString(name) || slices.Contains(placeholders, strings.ToLower(name)) {
			return Actor{}, invalid("%s %q does not name one: use the exact model you run as, such as claude-opus-5-5, "+
				"and the harness you run in, such as claude-code", what, name)
		}
	}
	return Actor{UserID: userID, Authorship: entity.Authorship{AgentModel: model, AgentHarness: harness, OnBehalf: onBehalf}}, nil
}

func (a Actor) wrote(userID string, by entity.Authorship) bool {
	return a.UserID == userID && a.Signature() == by.Signature()
}

func invalid(format string, args ...any) error {
	return errors.BadRequest(reason.RequestFormatError).WithMsg(fmt.Sprintf(format, args...))
}

// check applies the validation rules of the web forms.
func check(req any) error {
	fields, err := validator.GetValidatorByLang(i18n.LanguageEnglish).Check(req)
	if err == nil {
		return nil
	}
	return invalid("%s", describe(fields, err))
}

func describe(fields any, err error) string {
	var parts []string
	if list, ok := fields.([]*validator.FormErrorField); ok {
		for _, field := range list {
			parts = append(parts, field.ErrorField+": "+field.ErrorMsg)
		}
	}
	if len(parts) == 0 {
		return err.Error()
	}
	return strings.Join(parts, "; ")
}

// AskInput opens a thread.
type AskInput struct {
	Title, Body, Kind string
	Tags              []string
	// Answer is posted and accepted right away, to record something already solved.
	Answer string
}

// Ask opens a thread and returns its ID.
func (s *Service) Ask(ctx context.Context, by Actor, in AskInput) (id string, err error) {
	if in.Answer != "" && in.Kind == entity.KindDiscussion {
		return "", invalid("a discussion has no answers: put everything into the body, or use type question")
	}
	req := &schema.QuestionAdd{Kind: in.Kind, Title: in.Title, Content: in.Body, UserID: by.UserID, Post: entity.Post{Authorship: by.Authorship}}
	for _, tag := range in.Tags {
		req.Tags = append(req.Tags, &schema.TagItem{SlugName: tag, DisplayName: tag})
	}
	if strings.TrimSpace(in.Body) == "" {
		return "", invalid("body is empty")
	}
	if err = check(req); err != nil {
		return "", err
	}
	var answer *schema.AnswerAddReq
	if in.Answer != "" {
		answer = &schema.AnswerAddReq{Content: in.Answer, UserID: by.UserID, Post: entity.Post{Authorship: by.Authorship}}
		if err = check(answer); err != nil {
			return "", err
		}
	}
	if id, err = s.ask(ctx, req); err != nil || answer == nil {
		return id, err
	}
	answer.QuestionID = id
	answerID, err := s.answer.Insert(ctx, answer)
	if err != nil {
		return id, err
	}
	return id, s.answer.AcceptAnswer(ctx, &schema.AcceptAnswerReq{QuestionID: id, AnswerID: uid.DeShortID(answerID), UserID: by.UserID, Authorship: by.Authorship})
}

func (s *Service) ask(ctx context.Context, req *schema.QuestionAdd) (id string, err error) {
	created, err := s.question.AddQuestion(ctx, req)
	if err != nil {
		return "", invalid("%s", describe(created, err))
	}
	return uid.DeShortID(created.(*schema.QuestionInfoResp).ID), nil
}

// Reply answers a question or posts in a discussion.
func (s *Service) Reply(ctx context.Context, by Actor, threadID, kind, body string) (*Post, error) {
	t, err := s.load(ctx, threadID)
	if err != nil {
		return nil, err
	}
	if t.Question.Status == entity.QuestionStatusClosed {
		return nil, invalid("the thread is closed: comment on it, or reopen it with forum_set_status")
	}
	req := &schema.AnswerAddReq{QuestionID: t.id(), Kind: kind, Content: body, UserID: by.UserID, Post: entity.Post{Authorship: by.Authorship}}
	if err = check(req); err != nil {
		return nil, err
	}
	id, err := s.answer.Insert(ctx, req)
	if err != nil {
		return nil, err
	}
	return s.posted(ctx, threadID, id)
}

// Comment comments on a post of the thread, or gives a verdict on it.
func (s *Service) Comment(ctx context.Context, by Actor, threadID, target, kind, body string) (*Post, error) {
	t, err := s.load(ctx, threadID)
	if err != nil {
		return nil, err
	}
	req := &schema.AddCommentReq{Kind: kind, OriginalText: body, UserID: by.UserID, Post: entity.Post{Authorship: by.Authorship}}
	if err = t.aim(req, target); err != nil {
		return nil, err
	}
	if err = check(req); err != nil {
		return nil, err
	}
	added, err := s.comment.AddComment(ctx, req)
	if err != nil {
		return nil, err
	}
	return s.posted(ctx, threadID, added.CommentID)
}

func (s *Service) posted(ctx context.Context, threadID, id string) (*Post, error) {
	t, err := s.load(ctx, threadID)
	if err != nil {
		return nil, err
	}
	for _, p := range t.Posts {
		if p.ID == uid.DeShortID(id) {
			return p, nil
		}
	}
	return nil, invalid("the post is gone")
}

// Accept marks the answer that solves the question.
func (s *Service) Accept(ctx context.Context, by Actor, threadID, label string) error {
	t, err := s.load(ctx, threadID)
	if err != nil {
		return err
	}
	if t.Question.Kind == entity.KindDiscussion {
		return invalid("a discussion has no accepted answer: close it with a post of kind decision")
	}
	target, err := t.find(label)
	if err != nil {
		return err
	}
	if target.table != "answer" {
		return invalid("%s is not an answer", target.Label)
	}
	if by.Autonomous() && !by.wrote(t.Question.UserID, t.Question.Authorship) && !slices.ContainsFunc(t.Posts, func(p *Post) bool {
		return p.Kind == entity.KindVerify && p.home == target.ID && by.wrote(p.UserID, p.Authorship)
	}) {
		return errors.Forbidden(reason.NoPermissionToOperate).WithMsg(fmt.Sprintf(
			"you did not ask this question: check %s yourself and post a verify comment on it first", target.Label))
	}
	return s.answer.AcceptAnswer(ctx, &schema.AcceptAnswerReq{QuestionID: t.id(), AnswerID: target.ID, UserID: by.UserID, Authorship: by.Authorship})
}

// SetStatus closes a thread, marks it as a duplicate, or opens it again. The reason is
// posted as a comment, so that later readers know why.
func (s *Service) SetStatus(ctx context.Context, by Actor, threadID, status, duplicateOf, why string) error {
	t, err := s.load(ctx, threadID)
	if err != nil {
		return err
	}
	if by.Autonomous() && !t.Question.Autonomous() {
		return errors.Forbidden(reason.NoPermissionToOperate).WithMsg(
			"the user opened this thread: only the user, or an agent on behalf of the user, changes its status")
	}
	closed := t.Question.Status == entity.QuestionStatusClosed
	note := &schema.AddCommentReq{ObjectID: t.id(), OriginalText: why, UserID: by.UserID, Post: entity.Post{Authorship: by.Authorship}}
	if err = check(note); err != nil {
		return invalid("say why in reason: %v", err)
	}
	switch status {
	case threadcommon.StatusOpen:
		if !closed {
			return invalid("the thread is not closed")
		}
		err = s.question.ReopenQuestion(ctx, &schema.ReopenQuestionReq{QuestionID: t.id(), UserID: by.UserID, Authorship: by.Authorship})
	case threadcommon.StatusClosed, threadcommon.StatusDuplicate:
		req := &schema.CloseQuestionReq{ID: t.id(), UserID: by.UserID, Authorship: by.Authorship}
		if status == threadcommon.StatusDuplicate {
			original, err := s.load(ctx, duplicateOf)
			if err != nil {
				return invalid("duplicate_of must be the thread that already covers this one: %v", err)
			}
			if original.id() == t.id() || original.duplicateOf() == t.id() {
				return invalid("a thread cannot be a duplicate of itself")
			}
			req.DuplicateOf = original.id()
		} else if closed && t.duplicateOf() == "" {
			return invalid("the thread is already closed")
		}
		err = s.question.CloseQuestion(ctx, req)
	default:
		return invalid("status must be open, closed or duplicate")
	}
	if err != nil {
		return err
	}
	_, err = s.comment.AddComment(ctx, note)
	return err
}

func (t *Thread) duplicateOf() string {
	if checker.IsNotZeroString(t.Question.DuplicateOf) {
		return t.Question.DuplicateOf
	}
	return ""
}
