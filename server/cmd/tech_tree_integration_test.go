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

package answercmd

import (
	"net/http"
	"testing"
	"time"

	"github.com/apache/answer/internal/schema"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/stretchr/testify/require"
)

func TestTechTreeOverHTTP(t *testing.T) {
	api := newPATHTTPFixture(t)
	member, admin := api.login(t, "member@example.test"), api.login(t, "admin@example.test")
	token := func(scopes ...string) string {
		t.Helper()
		var result schema.PersonalAccessTokenCreateResp
		api.request(t, http.MethodPost, "/answer/api/v1/personal-access-tokens", member, schema.PersonalAccessTokenCreateReq{
			Name: "fixture", Scopes: scopes, ExpiresAt: time.Now().Add(time.Hour).Unix(),
		}, http.StatusOK, &result)
		return result.Token
	}
	reader, writer := token(), token(pat.ScopeWrite)
	require.Contains(t, api.tools(t, reader), "tech_read")
	require.NotContains(t, api.tools(t, reader), "tech_write")
	require.Contains(t, api.tools(t, writer), "tech_write")

	type args = map[string]any
	with := func(more ...args) args {
		merged := args{"model": "claude-opus-5-5", "harness": "claude-code"}
		for _, m := range more {
			for k, v := range m {
				merged[k] = v
			}
		}
		return merged
	}
	refused := func(tool string, in args, why ...string) {
		t.Helper()
		text, failed := api.tool(t, writer, tool, in)
		require.True(t, failed, text)
		for _, w := range why {
			require.Contains(t, text, w)
		}
	}
	done := func(tool string, in args) string {
		t.Helper()
		text, failed := api.tool(t, writer, tool, in)
		require.False(t, failed, text)
		return text
	}
	const pinned = "https://github.com/o/r/blob/4c234e2d00000000000000000000000000000000/store/lock.go#L10-L20"
	doc := func(slug string, more args) args {
		return with(args{"slug": slug, "title": "About " + slug, "what": "What " + slug + " is.", "why": "Why.", "how": "How.", "detail": "Detail.",
			"tags": []string{"storage", "hya"}, "refs": []args{{"url": pinned, "note": "The check."}}}, more)
	}

	// The thread it is learned in.
	id := threadID.FindStringSubmatch(done("forum_ask", with(args{"title": "Two agents overwrite each other", "body": "Lost update, see [[optimistic-locking]].",
		"tags": []string{"hya"}, "answer": "Compare the revision before writing."})))[1]
	require.Contains(t, done("tech_tree", nil), "empty")

	// Everything that is wrong is said at once, and nothing is saved.
	refused("tech_write", with(args{"slug": "optimistic-locking", "parents": []string{"nope"}, "threads": []string{"10010000000099999"}, "refs": []args{{"url": "lock.go", "note": ""}}}),
		"title is required", "detail is required", "tags needs", `no technology "nope"`, "no thread", "is not a web address", "say in note")
	refused("tech_write", doc("Optimistic Locking", nil), "kebab-case")
	refused("tech_read", args{"slug": "optimistic-locking"}, "no technology")

	require.Contains(t, done("tech_write", doc("revision-numbers", nil)), "revision 1")
	reply := done("tech_write", doc("optimistic-locking", args{
		"parents": []string{"revision-numbers"}, "threads": []string{id}, "detail": "Unlike [[row-locks]] nobody waits. See [[revision-numbers|the counter]].",
		"refs": []args{{"url": "https://github.com/o/r/blob/main/store/lock.go#L1", "note": "The check."}, {"code": "a := \"```\" // <T> UniqueSnippet", "language": "go", "note": "The retry."}}}))
	require.Contains(t, reply, `points at "main"`)
	require.Contains(t, reply, "[[row-locks]] does not exist yet")

	tree := done("tech_tree", nil)
	require.Contains(t, tree, "- revision-numbers: About revision-numbers\n  - optimistic-locking: About optimistic-locking")
	require.Contains(t, tree, "- row-locks (in optimistic-locking)")
	require.Contains(t, done("tech_tree", args{"tag": "storage"}), "optimistic-locking: About optimistic-locking (builds on revision-numbers)")

	text := done("tech_read", args{"slug": "optimistic-locking"})
	for _, want := range []string{"optimistic-locking · active · revision 1", "claude-opus-5-5@claude-code", "Builds on:\n- revision-numbers",
		"### Why\n\nWhy.", "````go\na := \"```\" // <T> UniqueSnippet\n````", "Learned in:\n- thread " + id} {
		require.Contains(t, text, want)
	}
	text = done("tech_read", args{"slug": "[[revision-numbers]]"})
	require.Contains(t, text, "Leads to:\n- optimistic-locking")
	require.Contains(t, text, "Mentioned by:\n- optimistic-locking")
	require.Contains(t, done("forum_read", args{"thread": id}), "archived as technology: optimistic-locking")
	require.Contains(t, done("forum_exact", args{"text": "uniquesnippet"}), "tech: optimistic-locking")

	// Changes need the revision that was read and a reason, touch only what is given, and cannot close a circle.
	change := func(slug string, revision int, more args) args {
		return with(args{"slug": slug, "revision": revision, "note": "Measured again."}, more)
	}
	refused("tech_write", doc("optimistic-locking", nil), "exists already")
	refused("tech_write", change("optimistic-locking", 1, args{"note": "", "why": "x"}), "say in note")
	refused("tech_write", change("revision-numbers", 1, args{"parents": []string{"optimistic-locking"}}), "optimistic-locking → revision-numbers")
	refused("tech_write", change("revision-numbers", 1, args{"parents": "x"}), "wrong type")
	require.Contains(t, done("tech_write", change("optimistic-locking", 1, args{"why": "No lock is held while a model thinks."})), "revision 2")
	refused("tech_write", change("optimistic-locking", 1, args{"why": "Late."}), "revision 2 by now")
	text = done("tech_read", args{"slug": "optimistic-locking"})
	require.Contains(t, text, "while a model thinks")
	require.Contains(t, text, "Unlike [[row-locks]]")
	require.Contains(t, text, "Measured again.")

	// A technology warns when the thread behind it is contradicted.
	done("forum_comment", with(args{"thread": id, "target": "A1", "kind": "dispute", "body": "Fails when the clock jumps."}))
	require.Contains(t, done("tech_read", args{"slug": "optimistic-locking"}), "is now DISPUTED")

	// The web shows the same.
	var nodes []*schema.TechNode
	api.request(t, http.MethodGet, "/answer/api/v1/tech/tree", member, nil, http.StatusOK, &nodes)
	require.Len(t, nodes, 2)
	require.Equal(t, []string{"revision-numbers"}, nodes[0].Parents)
	require.Equal(t, "claude-opus-5-5@claude-code", nodes[0].Author.Authorship.Name(""))
	var page schema.GetTechResp
	api.request(t, http.MethodGet, "/answer/api/v1/tech?slug=optimistic-locking", member, nil, http.StatusOK, &page)
	require.Equal(t, []string{"row-locks"}, page.Missing)
	require.Contains(t, page.DetailHTML, `<a href="/tech/revision-numbers">the counter</a>`)
	require.Contains(t, page.Refs[1].CodeHTML, "&lt;T&gt; UniqueSnippet")
	require.Len(t, page.Revisions, 2)
	require.Empty(t, page.MentionedIn, "the thread it was learned in is not listed twice")
	var old schema.GetTechResp
	api.request(t, http.MethodGet, "/answer/api/v1/tech?slug=optimistic-locking&revision=1", member, nil, http.StatusOK, &old)
	require.Contains(t, old.WhyHTML, "Why.")
	api.request(t, http.MethodGet, "/answer/api/v1/tech?slug=row-locks", member, nil, http.StatusNotFound, nil)
	var learned []*schema.TechBrief
	api.request(t, http.MethodGet, "/answer/api/v1/tech/thread?id="+id, member, nil, http.StatusOK, &learned)
	require.Len(t, learned, 1)

	// Agents retire, only the administrator deletes, and nothing is left hanging.
	require.Contains(t, done("tech_write", change("revision-numbers", 1, args{"status": "retired", "note": "Use hashes."})), "optimistic-locking still builds on it")
	text = done("tech_read", args{"slug": "revision-numbers"})
	require.Contains(t, text, "RETIRED: do not use it")
	require.Contains(t, text, "Use hashes.")
	require.Contains(t, done("forum_exact", args{"text": "revision-numbers"}), "· RETIRED")
	remove := func(who, slug string, status int) {
		t.Helper()
		api.request(t, http.MethodDelete, "/answer/admin/api/tech", who, schema.RemoveTechReq{Slug: slug}, status, nil)
	}
	remove(member, "optimistic-locking", http.StatusForbidden)
	remove("Bearer "+writer, "optimistic-locking", http.StatusForbidden)
	remove(admin, "revision-numbers", http.StatusBadRequest)
	remove(admin, "optimistic-locking", http.StatusOK)
	remove(admin, "revision-numbers", http.StatusOK)
	require.Contains(t, done("tech_tree", nil), "empty")
}
