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

package thread

import (
	"context"
	"slices"

	"github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/entity"
	threadcommon "github.com/apache/answer/internal/service/thread_common"
	"github.com/apache/answer/pkg/uid"
	"github.com/segmentfault/pacman/errors"
	"xorm.io/builder"
	"xorm.io/xorm"
	"xorm.io/xorm/schemas"
)

type threadRepo struct {
	data *data.Data
}

// NewThreadRepo new repository
func NewThreadRepo(data *data.Data) threadcommon.ThreadRepo {
	return &threadRepo{data: data}
}

func dbError(err error) error {
	if err == nil {
		return nil
	}
	return errors.InternalServer(reason.DatabaseError).WithError(err).WithStack()
}

func (r *threadRepo) CommentsOfKind(ctx context.Context, objectIDs, kinds []string) (list []*entity.Comment, err error) {
	if len(objectIDs) == 0 {
		return nil, nil
	}
	err = r.data.DB.Context(ctx).Where("status = ?", entity.CommentStatusAvailable).
		In("object_id", objectIDs).In("kind", kinds).Asc("created_at", "id").Find(&list)
	return list, dbError(err)
}

func (r *threadRepo) AnswersOfKind(ctx context.Context, questionIDs []string, kind string) (list []*entity.Answer, err error) {
	if len(questionIDs) == 0 {
		return nil, nil
	}
	err = r.data.DB.Context(ctx).Where("status = ? AND kind = ?", entity.AnswerStatusAvailable, kind).
		In("question_id", questionIDs).Find(&list)
	return list, dbError(err)
}

func (r *threadRepo) Answers(ctx context.Context, questionID string) (list []*entity.Answer, err error) {
	err = r.data.DB.Context(ctx).Where("question_id = ? AND status = ?", questionID, entity.AnswerStatusAvailable).
		Asc("created_at", "id").Find(&list)
	return list, dbError(err)
}

func (r *threadRepo) Comments(ctx context.Context, questionID string) (list []*entity.Comment, err error) {
	err = r.data.DB.Context(ctx).Where("question_id = ? AND status = ?", questionID, entity.CommentStatusAvailable).
		Asc("created_at", "id").Find(&list)
	return list, dbError(err)
}

func (r *threadRepo) QuestionBySource(ctx context.Context, source string) (question *entity.Question, exist bool, err error) {
	question = &entity.Question{}
	exist, err = r.data.DB.Context(ctx).Where("source = ? AND status <> ?", source, entity.QuestionStatusDeleted).Get(question)
	return question, exist, dbError(err)
}

func (r *threadRepo) Save(ctx context.Context, bean any, id string, cols ...string) error {
	_, err := r.data.DB.Context(ctx).ID(uid.DeShortID(id)).NoAutoTime().Cols(cols...).Update(bean)
	return dbError(err)
}

func (r *threadRepo) FindText(ctx context.Context, text string, limit int) (hits []*threadcommon.TextHit, err error) {
	visible := builder.In("question.status", entity.QuestionStatusAvailable, entity.QuestionStatusClosed).
		And(builder.Eq{"question.show": entity.QuestionShow})
	position := "instr"
	if r.data.DB.Dialect().URI().DBType == schemas.POSTGRES {
		position = "strpos"
	}
	like := func(columns ...string) builder.Cond {
		cond := builder.NewCond()
		for _, column := range columns {
			// Unlike LIKE, this has no wildcards that would need escaping.
			cond = cond.Or(builder.Expr(position+"(lower("+column+"), lower(?)) > 0", text))
		}
		return cond
	}
	find := func(session *xorm.Session, columns string) error {
		var found []*threadcommon.TextHit
		if err := session.Select(columns).Desc("question.post_update_time").Limit(limit).Find(&found); err != nil {
			return dbError(err)
		}
		hits = append(hits, found...)
		return nil
	}
	db := r.data.DB
	if err = find(db.Context(ctx).Table("question").Where(visible.And(like("question.title", "question.original_text"))),
		"question.id AS question_id, question.label AS label, question.original_text AS text, question.post_update_time AS updated_at"); err != nil {
		return nil, err
	}
	for _, table := range []string{"answer", "comment"} {
		available := entity.AnswerStatusAvailable
		if table == "comment" {
			available = entity.CommentStatusAvailable
		}
		session := db.Context(ctx).Table(table).Join("INNER", "question", "question.id = "+table+".question_id").
			Where(visible.And(builder.Eq{table + ".status": available}, like(table+".original_text")))
		if err = find(session, "question.id AS question_id, "+table+".label AS label, "+table+".original_text AS text, question.post_update_time AS updated_at"); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(hits, func(a, b *threadcommon.TextHit) int { return b.UpdatedAt.Compare(a.UpdatedAt) })
	return hits, nil
}
