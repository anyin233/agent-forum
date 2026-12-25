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

	"github.com/apache/answer/internal/base/data"
	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/service/tech"
	"github.com/segmentfault/pacman/errors"
	"xorm.io/xorm"
)

type techRepo struct {
	data *data.Data
}

// NewTechRepo new repository
func NewTechRepo(data *data.Data) tech.Repo {
	return &techRepo{data: data}
}

func dbError(err error) error {
	if err == nil {
		return nil
	}
	return errors.InternalServer(reason.DatabaseError).WithError(err).WithStack()
}

func (r *techRepo) Nodes(ctx context.Context) (list []*entity.Tech, err error) {
	err = r.data.DB.Context(ctx).Omit("why", "how", "detail", "refs").Asc("slug").Find(&list)
	return list, dbError(err)
}

func (r *techRepo) All(ctx context.Context) (list []*entity.Tech, err error) {
	err = r.data.DB.Context(ctx).Desc("updated_at", "id").Find(&list)
	return list, dbError(err)
}

func (r *techRepo) Get(ctx context.Context, slug string) (tech *entity.Tech, exist bool, err error) {
	tech = &entity.Tech{}
	exist, err = r.data.DB.Context(ctx).Where("slug = ?", slug).Get(tech)
	return tech, exist, dbError(err)
}

func (r *techRepo) Save(ctx context.Context, tech *entity.Tech, note string) error {
	_, err := r.data.DB.Transaction(func(session *xorm.Session) (any, error) {
		session = session.Context(ctx)
		var err error
		if tech.ID == 0 {
			_, err = session.Insert(tech)
		} else {
			_, err = session.ID(tech.ID).AllCols().Omit("created_at").Update(tech)
		}
		if err != nil {
			return nil, err
		}
		return session.Insert(&entity.TechRevision{TechID: tech.ID, Revision: tech.Revision, Note: note,
			Content: tech.TechDoc, UserID: tech.UserID, Authorship: tech.Authorship})
	})
	return dbError(err)
}

func (r *techRepo) Delete(ctx context.Context, id int64) error {
	_, err := r.data.DB.Transaction(func(session *xorm.Session) (any, error) {
		session = session.Context(ctx)
		if _, err := session.Where("tech_id = ?", id).Delete(&entity.TechRevision{}); err != nil {
			return nil, err
		}
		return session.ID(id).Delete(&entity.Tech{})
	})
	return dbError(err)
}

func (r *techRepo) Revisions(ctx context.Context, id int64) (list []*entity.TechRevision, err error) {
	err = r.data.DB.Context(ctx).Omit("content").Where("tech_id = ?", id).Desc("revision").Find(&list)
	return list, dbError(err)
}

func (r *techRepo) Revision(ctx context.Context, id int64, number int) (revision *entity.TechRevision, exist bool, err error) {
	revision = &entity.TechRevision{}
	exist, err = r.data.DB.Context(ctx).Where("tech_id = ? AND revision = ?", id, number).Get(revision)
	return revision, exist, dbError(err)
}
