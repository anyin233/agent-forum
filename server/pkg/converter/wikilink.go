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
	"regexp"
	"slices"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// TechPath is where the page of a technology is, followed by its slug.
const TechPath = "/tech/"

// TechSlug is what the name of a technology looks like in a link.
var TechSlug = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z0-9]+)*$`)

// [[slug]] or [[slug|other words]]. Text such as [[ -f x ]] or [[1]] is not a link.
var wikiLink = regexp.MustCompile(`^\[\[([a-z][a-z0-9]*(?:-[a-z0-9]+)*)(?:\|([^\[\]|\n]+))?\]\]`)

// MaxTechSlug is the greatest length of a slug.
const MaxTechSlug = 64

// wikiLinkExtension turns [[slug]] into a link to that technology, except in code.
type wikiLinkExtension struct{}

func (wikiLinkExtension) Extend(m goldmark.Markdown) {
	// Before the parser of ordinary links, which has priority 200.
	m.Parser().AddOptions(parser.WithInlineParsers(util.Prioritized(wikiLinkParser{}, 199)))
}

type wikiLinkParser struct{}

func (wikiLinkParser) Trigger() []byte { return []byte{'['} }

func (wikiLinkParser) Parse(_ ast.Node, block text.Reader, _ parser.Context) ast.Node {
	line, segment := block.PeekLine()
	m := wikiLink.FindSubmatchIndex(line)
	if m == nil || m[3]-m[2] < 2 || m[3]-m[2] > MaxTechSlug {
		return nil
	}
	if m[1] < len(line) && line[m[1]] == '(' {
		return nil // an ordinary link whose text is in brackets
	}
	label := text.NewSegment(segment.Start+m[2], segment.Start+m[3])
	if m[4] >= 0 {
		label = text.NewSegment(segment.Start+m[4], segment.Start+m[5])
	}
	link := ast.NewLink()
	link.Destination = append([]byte(TechPath), line[m[2]:m[3]]...)
	link.AppendChild(link, ast.NewTextSegment(label))
	block.Advance(m[1])
	return link
}

// WikiLinks returns the slugs of the technologies that the Markdown text links to, as
// [[slug]] or by the path of the page, each once, sorted.
func WikiLinks(source string) []string {
	slugs := []string{}
	doc := goldmark.New(goldmark.WithExtensions(extension.GFM, extension.Footnote, wikiLinkExtension{})).
		Parser().Parse(text.NewReader([]byte(source)))
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if link, ok := node.(*ast.Link); ok && entering {
			if slug, found := strings.CutPrefix(string(link.Destination), TechPath); found && TechSlug.MatchString(slug) {
				slugs = append(slugs, slug)
			}
		}
		return ast.WalkContinue, nil
	})
	slices.Sort(slugs)
	return slices.Compact(slugs)
}
