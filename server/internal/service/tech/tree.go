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
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/apache/answer/internal/entity"
)

// tree is all technologies and how they are related. A technology can build on several
// others, so it is a graph without cycles rather than a tree.
type tree struct {
	nodes    []*entity.Tech // by slug
	bySlug   map[string]*entity.Tech
	children map[string][]*entity.Tech
}

func newTree(nodes []*entity.Tech) *tree {
	t := &tree{nodes: nodes, bySlug: make(map[string]*entity.Tech), children: make(map[string][]*entity.Tech)}
	for _, n := range nodes {
		t.bySlug[n.Slug] = n
		for _, parent := range n.Parents {
			t.children[parent] = append(t.children[parent], n)
		}
	}
	return t
}

// parentProblems checks the parents that a technology is about to get.
func (t *tree) parentProblems(slug string, parents []string) (problems []string) {
	for _, parent := range parents {
		if parent == slug {
			problems = append(problems, "parents: a technology cannot build on itself")
		} else if t.bySlug[parent] == nil {
			problems = append(problems, fmt.Sprintf("parents: no technology %q. Archive it first, or only mention it in the text as [[%s]]", parent, parent))
		} else if path := t.path(parent, slug, map[string]bool{}); path != nil {
			problems = append(problems, fmt.Sprintf("parents: %s builds on %s already (%s)", parent, slug, strings.Join(path, " → ")))
		}
	}
	return problems
}

// path returns the way from a technology down to one it builds on, nil if it does not.
func (t *tree) path(from, to string, seen map[string]bool) []string {
	if from == to {
		return []string{to}
	}
	if seen[from] || t.bySlug[from] == nil {
		return nil
	}
	seen[from] = true
	for _, parent := range t.bySlug[from].Parents {
		if rest := t.path(parent, to, seen); rest != nil {
			return append([]string{from}, rest...)
		}
	}
	return nil
}

func (t *tree) warnings(tech *entity.Tech) (warnings []string) {
	for i, r := range tech.Refs {
		if l := parseLink(r.URL); l.at != "" && !l.pinned {
			warnings = append(warnings, fmt.Sprintf("refs[%d] points at %q, which moves on: link to a commit, so that the lines stay right", i, l.at))
		}
	}
	for _, slug := range tech.Links {
		if t.bySlug[slug] == nil {
			warnings = append(warnings, fmt.Sprintf("[[%s]] does not exist yet: archive it if it is a technology of its own", slug))
		}
	}
	for _, parent := range tech.Parents {
		// The shorter way is implied by the longer one.
		if i := slices.IndexFunc(tech.Parents, func(other string) bool {
			return other != parent && t.path(other, parent, map[string]bool{}) != nil
		}); i >= 0 {
			warnings = append(warnings, fmt.Sprintf("the parent %s is implied by %s, which builds on it", parent, tech.Parents[i]))
		}
	}
	if tech.Status == entity.TechRetired {
		for _, child := range t.children[tech.Slug] {
			if child.Status == entity.TechActive {
				warnings = append(warnings, fmt.Sprintf("%s still builds on it", child.Slug))
			}
		}
	}
	return warnings
}

// missing returns the slugs that texts mention and no technology has, with the mentioning ones.
func (t *tree) missing() (slugs []string, mentionedBy map[string][]string) {
	mentionedBy = make(map[string][]string)
	for _, n := range t.nodes {
		for _, slug := range n.Links {
			if t.bySlug[slug] == nil {
				mentionedBy[slug] = append(mentionedBy[slug], n.Slug)
			}
		}
	}
	for slug := range mentionedBy {
		slugs = append(slugs, slug)
	}
	slices.Sort(slugs)
	return slugs, mentionedBy
}

func (t *tree) backlinks(slug string) (from []*entity.Tech) {
	for _, n := range t.nodes {
		if slices.Contains(n.Links, slug) {
			from = append(from, n)
		}
	}
	return from
}

func (t *tree) find(slugs []string) (found []*entity.Tech) {
	for _, slug := range slugs {
		if n := t.bySlug[slug]; n != nil {
			found = append(found, n)
		}
	}
	return found
}

// outline draws the tree as nested lists. A technology with several parents is drawn in
// full under the first and named under the others.
func (t *tree) outline() string {
	var b strings.Builder
	drawn := make(map[string]bool)
	var draw func(n *entity.Tech, under string, depth int)
	draw = func(n *entity.Tech, under string, depth int) {
		indent := strings.Repeat("  ", depth)
		if drawn[n.Slug] {
			fmt.Fprintf(&b, "%s- %s (see above)\n", indent, n.Slug)
			return
		}
		drawn[n.Slug] = true
		fmt.Fprintf(&b, "%s- %s", indent, line(n))
		if others := slices.DeleteFunc(slices.Clone(n.Parents), func(p string) bool { return p == under }); len(others) > 0 {
			fmt.Fprintf(&b, " (also builds on %s)", strings.Join(others, ", "))
		}
		b.WriteString("\n")
		for _, child := range t.children[n.Slug] {
			draw(child, n.Slug, depth+1)
		}
	}
	for _, n := range t.nodes {
		if len(t.find(n.Parents)) == 0 {
			draw(n, "", 0)
		}
	}
	return b.String()
}

func line(n *entity.Tech) string {
	text := n.Slug + ": " + n.Title
	if n.Status == entity.TechRetired {
		text += " [RETIRED]"
	}
	return text
}

// link is a reference taken apart for readers.
type link struct {
	label, at string
	pinned    bool
}

var (
	githubFile = regexp.MustCompile(`^https?://github\.com/([^/]+/[^/]+)/(?:blob|tree)/([^/?#]+)/([^?#]+)(?:\?[^#]*)?(?:#(L\d+)(?:C\d+)?(?:-(L\d+)(?:C\d+)?)?)?$`)
	githubAny  = regexp.MustCompile(`^https?://github\.com/([^/]+/[^/?#]+)/?([^?#]*)`)
	commitHash = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

func parseLink(address string) link {
	if m := githubFile.FindStringSubmatch(address); m != nil {
		label := m[1] + " " + m[3]
		if m[4] != "" {
			label += "#" + m[4]
		}
		if m[5] != "" {
			label += "-" + m[5]
		}
		l := link{label: label, at: m[2], pinned: commitHash.MatchString(m[2])}
		if l.pinned {
			l.at = l.at[:7]
		}
		return l
	}
	if m := githubAny.FindStringSubmatch(address); m != nil {
		return link{label: strings.TrimSpace(m[1] + " " + m[2])}
	}
	return link{label: address}
}
