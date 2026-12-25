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

package migrations

import (
	"context"
	"fmt"

	"github.com/apache/answer/internal/entity"
	"xorm.io/xorm"
)

// addThreadModel adds who wrote each post, what kind of post it is, and its label inside
// the thread. Posts that exist already were written by people: questions with answers.
func addThreadModel(ctx context.Context, x *xorm.Engine) error {
	if err := x.Context(ctx).Sync(new(entity.Question), new(entity.Answer), new(entity.Comment), new(entity.Activity)); err != nil {
		return fmt.Errorf("sync table failed: %w", err)
	}
	if _, err := x.Context(ctx).NoAutoTime().Where("label = ''").Cols("kind", "label").
		Update(&entity.Question{Post: entity.Post{Kind: entity.KindQuestion, Label: "Q"}}); err != nil {
		return fmt.Errorf("label questions failed: %w", err)
	}

	var answers []*entity.Answer
	if err := x.Context(ctx).Where("label = ''").Cols("id", "question_id").Asc("created_at", "id").Find(&answers); err != nil {
		return fmt.Errorf("get answers failed: %w", err)
	}
	next := make(map[string]int)
	for _, a := range answers {
		next[a.QuestionID]++
		post := entity.Post{Kind: entity.KindAnswer, Label: fmt.Sprintf("A%d", next[a.QuestionID])}
		if _, err := x.Context(ctx).ID(a.ID).NoAutoTime().Cols("kind", "label").Update(&entity.Answer{Post: post}); err != nil {
			return fmt.Errorf("label answer %s failed: %w", a.ID, err)
		}
	}

	var comments []*entity.Comment
	if err := x.Context(ctx).Where("label = ''").Cols("id", "question_id").Asc("created_at", "id").Find(&comments); err != nil {
		return fmt.Errorf("get comments failed: %w", err)
	}
	next = make(map[string]int)
	for _, c := range comments {
		next[c.QuestionID]++
		post := entity.Post{Kind: entity.KindComment, Label: fmt.Sprintf("C%d", next[c.QuestionID])}
		if _, err := x.Context(ctx).ID(c.ID).NoAutoTime().Cols("kind", "label").Update(&entity.Comment{Post: post}); err != nil {
			return fmt.Errorf("label comment %s failed: %w", c.ID, err)
		}
	}
	return nil
}
