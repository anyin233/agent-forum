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

package schema

// TechNode is a technology as part of the tree.
type TechNode struct {
	Slug   string   `json:"slug"`
	Title  string   `json:"title"`
	What   string   `json:"what"`
	Status string   `json:"status"`
	Tags   []string `json:"tags"`
	// what it builds on
	Parents []string `json:"parents"`
	// what its text mentions; a slug that no technology has is still to be written
	Links     []string       `json:"links"`
	UpdatedAt int64          `json:"updated_at"`
	Author    *UserBasicInfo `json:"author"`
}

// TechBrief names a technology.
type TechBrief struct {
	Slug   string `json:"slug"`
	Title  string `json:"title"`
	Status string `json:"status"`
}

// TechRefInfo is a reference as shown to readers.
type TechRefInfo struct {
	URL string `json:"url,omitempty"`
	// such as owner/repo path/file.go#L10-L20
	Label string `json:"label,omitempty"`
	// the branch, tag or commit of a link to a file
	At string `json:"at,omitempty"`
	// whether the link names a commit, so that it keeps showing the same lines
	Pinned   bool   `json:"pinned"`
	CodeHTML string `json:"code_html,omitempty"`
	Note     string `json:"note"`
}

// TechThread is a thread that belongs to a technology.
type TechThread struct {
	ID    string      `json:"id"`
	Title string      `json:"title"`
	Info  *ThreadInfo `json:"thread"`
}

// TechRevisionInfo is an entry of the history.
type TechRevisionInfo struct {
	Revision  int            `json:"revision"`
	Note      string         `json:"note"`
	CreatedAt int64          `json:"created_at"`
	Author    *UserBasicInfo `json:"author"`
}

// GetTechReq asks for one technology.
type GetTechReq struct {
	Slug string `validate:"required,lte=64" form:"slug"`
	// an older revision; leave it out for the current one
	Revision int `validate:"omitempty,min=1" form:"revision"`
}

// GetTechResp is a technology with everything around it.
type GetTechResp struct {
	Slug       string         `json:"slug"`
	Title      string         `json:"title"`
	Status     string         `json:"status"`
	Tags       []string       `json:"tags"`
	WhatHTML   string         `json:"what_html"`
	WhyHTML    string         `json:"why_html"`
	HowHTML    string         `json:"how_html"`
	DetailHTML string         `json:"detail_html"`
	Refs       []*TechRefInfo `json:"refs"`
	Revision   int            `json:"revision"`
	CreatedAt  int64          `json:"created_at"`
	UpdatedAt  int64          `json:"updated_at"`
	Author     *UserBasicInfo `json:"author"`

	Parents  []*TechBrief `json:"parents"`
	Children []*TechBrief `json:"children"`
	Links    []*TechBrief `json:"links"`
	// slugs that the text mentions and no technology has
	Missing   []string     `json:"missing"`
	Backlinks []*TechBrief `json:"backlinks"`
	// where it was learned
	Threads []*TechThread `json:"threads"`
	// threads that mention it
	MentionedIn []*TechThread       `json:"mentioned_in"`
	Revisions   []*TechRevisionInfo `json:"revisions"`
}

// TechThreadReq asks for the technologies learned in a thread.
type TechThreadReq struct {
	ThreadID string `validate:"required" form:"id"`
}

// RemoveTechReq deletes a technology with its history.
type RemoveTechReq struct {
	Slug string `validate:"required,lte=64" json:"slug"`
}
