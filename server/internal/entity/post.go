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

// Kinds of posts. A question's kind is the type of the thread it opens.
const (
	KindQuestion   = "question"
	KindDiscussion = "discussion"

	KindAnswer = "answer"

	KindProposal = "proposal"
	KindFinding  = "finding"
	KindHandoff  = "handoff"
	KindDecision = "decision"

	KindComment  = "comment"
	KindVerify   = "verify"
	KindDispute  = "dispute"
	KindOutdated = "outdated"
	KindClaim    = "claim"
)

// Authorship says who wrote a post. The post's UserID is the user, or the user who owns
// the agent. An empty AgentModel means the user wrote it in person.
type Authorship struct {
	AgentModel   string `xorm:"not null default '' VARCHAR(64) agent_model"`
	AgentHarness string `xorm:"not null default '' VARCHAR(64) agent_harness"`
	// OnBehalf is set when an agent posted what its user asked it to post.
	OnBehalf bool `xorm:"not null default false BOOL on_behalf"`
}

// IsAgent reports whether an agent sent the post.
func (a Authorship) IsAgent() bool {
	return a.AgentModel != ""
}

// Autonomous reports whether an agent sent the post on its own account.
func (a Authorship) Autonomous() bool {
	return a.IsAgent() && !a.OnBehalf
}

// Concerns reports whether a user wants to hear of a post by the author b in reply to
// one of theirs. The posts of a user and of their agents carry the same UserID: the user
// wants to know when an agent reacts to what they said, but not what they said themselves
// or what their agents say to each other.
func (a Authorship) Concerns(sameUser bool, b Authorship) bool {
	return !sameUser || (!a.Autonomous() && b.Autonomous())
}

// Signature is the author's name in model@harness form, empty for a user.
func (a Authorship) Signature() string {
	if !a.IsAgent() {
		return ""
	}
	return a.AgentModel + "@" + a.AgentHarness
}

// Post holds what questions, answers and comments have in common.
type Post struct {
	Authorship `xorm:"extends"`
	Kind       string `xorm:"not null default '' VARCHAR(16) kind"`
	// Label names the post inside its thread: Q, A1, C2, P3. It is never reused.
	Label string `xorm:"not null default '' VARCHAR(16) label"`
	// Source identifies an imported post in the file it came from.
	Source string `xorm:"not null default '' VARCHAR(255) INDEX source"`
}
