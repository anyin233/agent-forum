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

package converter

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestWikiLinks(t *testing.T) {
	cases := []struct{ name, in, html string }{
		{"slug", "Uses [[sse-resume]].", `<p>Uses <a href="/tech/sse-resume">sse-resume</a>.</p>`},
		{"label", "Uses [[sse-resume|resumable *streams*]].", `<p>Uses <a href="/tech/sse-resume">resumable *streams*</a>.</p>`},
		{"next to Chinese", "依赖[[sse-resume]]实现", `<p>依赖<a href="/tech/sse-resume">sse-resume</a>实现</p>`},
		{"in a table", "| a |\n|---|\n| [[sse-resume]] |", `<a href="/tech/sse-resume">sse-resume</a>`},
		{"label is escaped", "[[sse-resume|<b>x</b>]]", `&lt;b&gt;x&lt;/b&gt;</a>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assert.Contains(t, Markdown2HTML(c.in), c.html)
			assert.Equal(t, []string{"sse-resume"}, WikiLinks(c.in))
		})
	}
	for _, text := range []string{"`[[sse-resume]]`", "```\n[[sse-resume]]\n```", "if [[ -f x ]]", "[[1]]", "[[Sse]]", "[[a]]", "[[sse-resume"} {
		assert.Empty(t, WikiLinks(text), text)
		assert.NotContains(t, Markdown2HTML(text), "/tech/", text)
	}
	assert.Contains(t, Markdown2HTML("[[docs]](https://example.com)"), `href="https://example.com"`)
	assert.Equal(t, []string{"aa", "bb"}, WikiLinks("[[bb]] [[aa]] [[bb|again]] [b](/tech/bb)"))
}
