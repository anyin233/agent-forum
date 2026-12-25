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

package entity

import "time"

// States of a technology. A retired one stays readable, so that nobody tries it again
// without knowing why it was given up.
const (
	TechActive  = "active"
	TechRetired = "retired"
)

// TechRef is evidence for a technology: a link, usually to code on GitHub, a snippet, or both.
type TechRef struct {
	URL      string `json:"url,omitempty"`
	Code     string `json:"code,omitempty"`
	Language string `json:"language,omitempty"`
	// Note says what the reference shows.
	Note string `json:"note"`
}

// TechDoc is what authors write about a technology. Every revision keeps a copy.
type TechDoc struct {
	Title  string    `xorm:"not null default '' VARCHAR(150) title" json:"title"`
	Status string    `xorm:"not null default '' VARCHAR(16) status" json:"status"`
	Tags   []string  `xorm:"TEXT json tags" json:"tags"`
	What   string    `xorm:"not null TEXT what" json:"what"`
	Why    string    `xorm:"not null TEXT why" json:"why"`
	How    string    `xorm:"not null TEXT how" json:"how"`
	Detail string    `xorm:"not null MEDIUMTEXT detail" json:"detail"`
	Refs   []TechRef `xorm:"MEDIUMTEXT json refs" json:"refs"`
	// Parents are the slugs of the technologies this one builds on.
	Parents []string `xorm:"TEXT json parents" json:"parents"`
	// Threads are the IDs of the threads it was learned in.
	Threads []string `xorm:"TEXT json threads" json:"threads"`
}

// Tech is a node of the technology tree: something the team knows how to do.
type Tech struct {
	ID        int64     `xorm:"not null pk autoincr BIGINT(20) id"`
	CreatedAt time.Time `xorm:"created TIMESTAMP created_at"`
	UpdatedAt time.Time `xorm:"updated TIMESTAMP updated_at"`
	// Slug names the technology in links such as [[slug]]. It never changes.
	Slug    string `xorm:"not null VARCHAR(64) UNIQUE slug"`
	TechDoc `xorm:"extends"`
	// Links are the slugs mentioned in the text as [[slug]]. They need not exist yet.
	Links    []string `xorm:"TEXT json links"`
	Revision int      `xorm:"not null default 1 INT(11) revision"`
	// Who wrote the current revision.
	UserID     string `xorm:"not null default 0 BIGINT(20) user_id"`
	Authorship `xorm:"extends"`
}

// TableName tech table name
func (Tech) TableName() string {
	return "tech"
}

// TechRevision is one version of a technology.
type TechRevision struct {
	ID        int64     `xorm:"not null pk autoincr BIGINT(20) id"`
	CreatedAt time.Time `xorm:"created TIMESTAMP created_at"`
	TechID    int64     `xorm:"not null BIGINT(20) UNIQUE(tech_revision) tech_id"`
	Revision  int       `xorm:"not null INT(11) UNIQUE(tech_revision) revision"`
	// Note says why the technology was changed.
	Note       string  `xorm:"not null default '' VARCHAR(500) note"`
	Content    TechDoc `xorm:"MEDIUMTEXT json content"`
	UserID     string  `xorm:"not null default 0 BIGINT(20) user_id"`
	Authorship `xorm:"extends"`
}

// TableName tech revision table name
func (TechRevision) TableName() string {
	return "tech_revision"
}
