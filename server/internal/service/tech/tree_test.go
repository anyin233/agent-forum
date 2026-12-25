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
	"testing"

	"github.com/apache/answer/internal/entity"
	"github.com/stretchr/testify/assert"
)

func node(slug string, parents ...string) *entity.Tech {
	return &entity.Tech{Slug: slug, TechDoc: entity.TechDoc{Title: slug, Status: entity.TechActive, Parents: parents}}
}

func TestTree(t *testing.T) {
	// base <- left, right <- top (a diamond), and one on its own
	top := node("top", "left", "right")
	top.Links = []string{"wanted"}
	tree := newTree([]*entity.Tech{node("alone"), node("base"), node("left", "base"), node("right", "base"), top})

	assert.Empty(t, tree.parentProblems("alone", []string{"top"}))
	assert.Contains(t, tree.parentProblems("base", []string{"top"})[0], "top → left → base")
	assert.Contains(t, tree.parentProblems("base", []string{"base"})[0], "itself")
	assert.Contains(t, tree.parentProblems("base", []string{"nope"})[0], "no technology")

	assert.Equal(t, `- alone: alone
- base: base
  - left: left
    - top: top (also builds on right)
  - right: right
    - top (see above)
`, tree.outline())
	slugs, by := tree.missing()
	assert.Equal(t, []string{"wanted"}, slugs)
	assert.Equal(t, []string{"top"}, by["wanted"])
	assert.Contains(t, tree.warnings(node("alone", "top", "base"))[0], "parent base is implied by top")
}

func TestParseLink(t *testing.T) {
	const file = "https://github.com/o/r/blob/"
	assert.Equal(t, link{"o/r a/b.go#L10-L20", "4c234e2", true}, parseLink(file+"4c234e2d00000000000000000000000000000000/a/b.go#L10-L20"))
	assert.Equal(t, link{"o/r README.md#L3", "main", false}, parseLink(file+"main/README.md?plain=1#L3C1"))
	assert.Equal(t, link{"o/r pull/12", "", false}, parseLink("https://github.com/o/r/pull/12#discussion_r1"))
	assert.Equal(t, link{"https://example.com/x", "", false}, parseLink("https://example.com/x"))
}
