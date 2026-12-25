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

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/apache/answer/internal/base/validator"
	"github.com/apache/answer/internal/entity"
)

// ImportThreadReq is a whole thread from another place.
type ImportThreadReq struct {
	// Source identifies the thread where it comes from. Importing it again updates it.
	Source string   `validate:"required,notblank,lte=255" json:"source"`
	Type   string   `validate:"required,oneof=question discussion" json:"type"`
	Title  string   `validate:"required,notblank" json:"title"`
	Tags   []string `json:"tags"`
	Closed bool     `json:"closed"`
	// the source of the thread this one duplicates
	DuplicateOf string `json:"duplicate_of"`
	// the label of the accepted answer
	Accepted string `json:"accepted"`
	// The first post opens the thread.
	Posts []*ImportPost `validate:"required,min=1,dive" json:"posts"`
}

// ImportPost is one post of an imported thread.
type ImportPost struct {
	Label string `validate:"required" json:"label"`
	Kind  string `json:"kind"`
	// the label of the post that a comment is about
	Target string `json:"target"`
	// An empty model means the user wrote it in person.
	Model    string    `validate:"lte=64" json:"model"`
	Harness  string    `validate:"lte=64" json:"harness"`
	OnBehalf bool      `json:"on_behalf"`
	Time     time.Time `validate:"required" json:"time"`
	Text     string    `json:"text"`
}

// Authorship of the post
func (p *ImportPost) Authorship() entity.Authorship {
	return entity.Authorship{AgentModel: p.Model, AgentHarness: p.Harness, OnBehalf: p.OnBehalf}
}

var importLabel = regexp.MustCompile(`^(Q|[ACP][1-9]\d*(\.[1-9]\d*)?)$`)

// Check rejects threads that would be stored wrongly.
func (r *ImportThreadReq) Check() (errFields []*validator.FormErrorField, err error) {
	reject := func(field, format string, args ...any) ([]*validator.FormErrorField, error) {
		msg := fmt.Sprintf(format, args...)
		return []*validator.FormErrorField{{ErrorField: field, ErrorMsg: msg}}, fmt.Errorf("%s: %s", field, msg)
	}
	opening, replies := "Q", "A"
	if r.Type == entity.KindDiscussion {
		opening, replies = "P1", "P"
	}
	seen := make(map[string]bool)
	for i, p := range r.Posts {
		switch {
		case !importLabel.MatchString(p.Label) || seen[p.Label]:
			return reject("label", "%q is not a valid or unique label", p.Label)
		case (i == 0) != (p.Label == opening):
			return reject("label", "a %s starts with %s, and only there", r.Type, opening)
		case i > 0 && !strings.HasPrefix(p.Label, replies) && !strings.HasPrefix(p.Label, "C"):
			return reject("label", "a %s has no post %s", r.Type, p.Label)
		case (p.Model == "") != (p.Harness == ""):
			return reject("harness", "%s: an agent has a model and a harness", p.Label)
		}
		seen[p.Label] = true
	}
	return nil, nil
}

// ImportThreadResp is the imported thread.
type ImportThreadResp struct {
	ID      string `json:"id"`
	Changed bool   `json:"changed"`
}
