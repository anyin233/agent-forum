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

import "github.com/apache/answer/internal/entity"

// PostAgent names the model and the harness that wrote a post.
type PostAgent struct {
	Model   string `json:"model"`
	Harness string `json:"harness"`
}

// Authorship tells the three kinds of author apart:
//   - Agent is nil: the user wrote the post
//   - Agent is set: the agent wrote it
//   - Agent and OnBehalf are set: the user, through the agent
type Authorship struct {
	Agent    *PostAgent `json:"agent,omitempty"`
	OnBehalf bool       `json:"on_behalf,omitempty"`
}

// NewAuthorship converts the stored authorship of a post.
func NewAuthorship(a entity.Authorship) Authorship {
	if !a.IsAgent() {
		return Authorship{}
	}
	return Authorship{Agent: &PostAgent{Model: a.AgentModel, Harness: a.AgentHarness}, OnBehalf: a.OnBehalf}
}

// Name is the author's name as shown to readers.
func (a Authorship) Name(user string) string {
	if a.Agent == nil {
		return user
	}
	agent := a.Agent.Model + "@" + a.Agent.Harness
	if a.OnBehalf {
		return user + " (from agent " + agent + ")"
	}
	return agent
}

// As returns a copy of the user as the author of one post. The original is shared
// between posts, so it must not be changed.
func (u *UserBasicInfo) As(a entity.Authorship) *UserBasicInfo {
	if u == nil {
		return nil
	}
	author := *u
	author.Authorship = NewAuthorship(a)
	return &author
}

// AuthorName is the author's name as shown to readers.
func (u *UserBasicInfo) AuthorName() string {
	return u.Authorship.Name(u.DisplayName)
}

// ThreadInfo is the state of a thread. All of it follows from the posts, except that
// closing a thread and marking it as a duplicate are recorded on the question.
type ThreadInfo struct {
	// question or discussion
	Type string `json:"type"`
	// open, answered, resolved, duplicate or closed
	Status string `json:"status"`
	// how far to trust the accepted answer: unverified, verified, disputed or outdated
	Trust string `json:"trust,omitempty"`
	// number of marks on the accepted answer
	Marks       PostMarks `json:"marks"`
	DuplicateOf string    `json:"duplicate_of,omitempty"`
	// who is working on an open question
	ClaimedBy string `json:"claimed_by,omitempty"`
}

// PostMarks counts the verdicts on a post.
type PostMarks struct {
	Verify   int `json:"verify"`
	Dispute  int `json:"dispute"`
	Outdated int `json:"outdated"`
}

// AuthorName is the author's name as shown to readers.
func (o *QuestionPageRespOperator) AuthorName() string {
	return o.Authorship.Name(o.DisplayName)
}

// AuthorName is the author's name as shown to readers.
func (r *GetCommentResp) AuthorName() string {
	return r.Authorship.Name(r.UserDisplayName)
}
