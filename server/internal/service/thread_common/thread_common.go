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

// Package threadcommon derives the state of a thread from its posts.
package threadcommon

import (
	"context"
	"time"

	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	"github.com/apache/answer/pkg/checker"
	"github.com/apache/answer/pkg/uid"
)

// States of a thread.
const (
	StatusOpen      = "open"
	StatusAnswered  = "answered"
	StatusResolved  = "resolved"
	StatusDuplicate = "duplicate"
	StatusClosed    = "closed"
)

const trustUnverified = "unverified"

// The last verdict on an answer decides how far to trust it.
var trustOf = map[string]string{
	entity.KindVerify:   "verified",
	entity.KindDispute:  "disputed",
	entity.KindOutdated: "outdated",
}

var verdicts = []string{entity.KindVerify, entity.KindDispute, entity.KindOutdated}

// TextHit is a post that contains a searched text.
type TextHit struct {
	QuestionID string
	Label      string
	Text       string
	UpdatedAt  time.Time // of the thread
}

// ThreadRepo reads the posts that decide the state of a thread.
type ThreadRepo interface {
	CommentsOfKind(ctx context.Context, objectIDs, kinds []string) ([]*entity.Comment, error)
	AnswersOfKind(ctx context.Context, questionIDs []string, kind string) ([]*entity.Answer, error)
	Answers(ctx context.Context, questionID string) ([]*entity.Answer, error)
	Comments(ctx context.Context, questionID string) ([]*entity.Comment, error)
	QuestionBySource(ctx context.Context, source string) (question *entity.Question, exist bool, err error)
	// Save updates only the given columns and leaves the timestamps alone.
	Save(ctx context.Context, bean any, id string, cols ...string) error
	FindText(ctx context.Context, text string, limit int) ([]*TextHit, error)
}

// ThreadCommon derives the state of threads.
type ThreadCommon struct {
	repo ThreadRepo
}

// NewThreadCommon new thread common service
func NewThreadCommon(repo ThreadRepo) *ThreadCommon {
	return &ThreadCommon{repo: repo}
}

// Visible reports whether readers can see the thread.
func Visible(q *entity.Question) bool {
	return q.Show == entity.QuestionShow && (q.Status == entity.QuestionStatusAvailable || q.Status == entity.QuestionStatusClosed)
}

// Verdict is what the comments on one answer say about it.
type Verdict struct {
	Trust string
	Marks schema.PostMarks
}

// Verdicts returns the verdict on each answer. An answer without marks is unverified.
func (tc *ThreadCommon) Verdicts(ctx context.Context, answerIDs []string) (map[string]Verdict, error) {
	ids := make([]string, 0, len(answerIDs))
	for _, id := range answerIDs {
		ids = append(ids, uid.DeShortID(id))
	}
	comments, err := tc.repo.CommentsOfKind(ctx, ids, verdicts)
	if err != nil {
		return nil, err
	}
	result := make(map[string]Verdict, len(ids))
	for _, id := range ids {
		result[id] = Verdict{Trust: trustUnverified}
	}
	for _, c := range comments {
		v := result[c.ObjectID]
		v.Trust = trustOf[c.Kind]
		switch c.Kind {
		case entity.KindVerify:
			v.Marks.Verify++
		case entity.KindDispute:
			v.Marks.Dispute++
		case entity.KindOutdated:
			v.Marks.Outdated++
		}
		result[c.ObjectID] = v
	}
	return result, nil
}

// Infos returns the state of each thread by question ID.
func (tc *ThreadCommon) Infos(ctx context.Context, questions []*entity.Question) (map[string]*schema.ThreadInfo, error) {
	var accepted, discussions, open []string
	for _, q := range questions {
		id := uid.DeShortID(q.ID)
		switch {
		case q.Kind == entity.KindDiscussion:
			discussions = append(discussions, id)
		case checker.IsNotZeroString(q.AcceptedAnswerID):
			accepted = append(accepted, uid.DeShortID(q.AcceptedAnswerID))
		default:
			open = append(open, id)
		}
	}
	verdictOf, err := tc.Verdicts(ctx, accepted)
	if err != nil {
		return nil, err
	}
	decisions, err := tc.repo.AnswersOfKind(ctx, discussions, entity.KindDecision)
	if err != nil {
		return nil, err
	}
	resolved := make(map[string]bool)
	for _, a := range decisions {
		resolved[a.QuestionID] = true
	}
	claimed, err := tc.claims(ctx, open)
	if err != nil {
		return nil, err
	}

	infos := make(map[string]*schema.ThreadInfo, len(questions))
	for _, q := range questions {
		id := uid.DeShortID(q.ID)
		info := &schema.ThreadInfo{Type: entity.KindQuestion, Status: StatusOpen}
		if q.Kind == entity.KindDiscussion {
			info.Type = entity.KindDiscussion
			if resolved[id] {
				info.Status = StatusResolved
			}
		} else if checker.IsNotZeroString(q.AcceptedAnswerID) {
			v := verdictOf[uid.DeShortID(q.AcceptedAnswerID)]
			info.Status, info.Trust, info.Marks = StatusAnswered, v.Trust, v.Marks
		}
		if checker.IsNotZeroString(q.DuplicateOf) {
			info.Status, info.DuplicateOf = StatusDuplicate, q.DuplicateOf
		} else if q.Status == entity.QuestionStatusClosed {
			info.Status = StatusClosed
		}
		if info.Status == StatusOpen {
			info.ClaimedBy = claimed[id]
		}
		infos[id] = info
	}
	return infos, nil
}

// Info returns the state of one thread.
func (tc *ThreadCommon) Info(ctx context.Context, question *entity.Question) (*schema.ThreadInfo, error) {
	infos, err := tc.Infos(ctx, []*entity.Question{question})
	if err != nil {
		return nil, err
	}
	return infos[uid.DeShortID(question.ID)], nil
}

// claims returns who is working on each open question. The claimant's next post in the
// thread releases the claim.
func (tc *ThreadCommon) claims(ctx context.Context, questionIDs []string) (map[string]string, error) {
	comments, err := tc.repo.CommentsOfKind(ctx, questionIDs, []string{entity.KindClaim})
	if err != nil {
		return nil, err
	}
	claimed := make(map[string]string)
	for _, claim := range comments {
		released, err := tc.released(ctx, claim)
		if err != nil {
			return nil, err
		}
		if released {
			continue
		}
		claimed[claim.ObjectID] = claim.Signature()
		if !claim.IsAgent() {
			claimed[claim.ObjectID] = "user"
		}
	}
	return claimed, nil
}

func (tc *ThreadCommon) released(ctx context.Context, claim *entity.Comment) (bool, error) {
	same := func(userID string, a entity.Authorship) bool {
		return userID == claim.UserID && a.Signature() == claim.Signature()
	}
	answers, err := tc.repo.Answers(ctx, claim.ObjectID)
	if err != nil {
		return false, err
	}
	for _, a := range answers {
		if same(a.UserID, a.Authorship) && !a.CreatedAt.Before(claim.CreatedAt) {
			return true, nil
		}
	}
	posts, err := tc.repo.Comments(ctx, claim.ObjectID)
	if err != nil {
		return false, err
	}
	for i, c := range posts {
		if c.ID != claim.ID {
			continue
		}
		for _, later := range posts[i+1:] {
			if same(later.UserID, later.Authorship) {
				return true, nil
			}
		}
	}
	return false, nil
}
