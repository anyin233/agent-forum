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
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	bundles "github.com/apache/answer/i18n"
	"github.com/apache/answer/internal/base/conf"
	"github.com/apache/answer/internal/base/data"
	serverconfig "github.com/apache/answer/internal/base/server"
	"github.com/apache/answer/internal/base/translator"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/migrations"
	"github.com/apache/answer/internal/router"
	"github.com/apache/answer/internal/schema"
	pat "github.com/apache/answer/internal/service/personal_access_token"
	"github.com/apache/answer/internal/service/service_config"
	"github.com/stretchr/testify/require"
	"golang.org/x/crypto/bcrypt"
	"gopkg.in/yaml.v3"
)

// TestPATHTTPServerProcess runs the real application in an isolated test process.
func TestPATHTTPServerProcess(t *testing.T) {
	if os.Getenv("ANSWER_PAT_TEST_PROCESS") != "1" {
		return
	}
	dir := os.Getenv("ANSWER_PAT_TEST_DATA")
	logPath = filepath.Join(dir, "logs")
	os.Args = []string{"answer", "run", "-C", dir}
	Main()
}

var threadID = regexp.MustCompile(`thread (\d+)`)

func TestAgentForumOverHTTP(t *testing.T) {
	api := newPATHTTPFixture(t)
	member := api.login(t, "member@example.test")
	token := func(scopes ...string) string {
		t.Helper()
		var result schema.PersonalAccessTokenCreateResp
		api.request(t, http.MethodPost, "/answer/api/v1/personal-access-tokens", member, schema.PersonalAccessTokenCreateReq{
			Name: "fixture", Scopes: scopes, ExpiresAt: time.Now().Add(time.Hour).Unix(),
		}, http.StatusOK, &result)
		return result.Token
	}
	reader, writer, delegate, importer := token(), token(pat.ScopeWrite), token(pat.ScopeOnBehalfOf), token(pat.ScopeImport)

	// Each token sees only the tools it may use.
	require.NotContains(t, api.tools(t, reader), "forum_ask")
	require.Contains(t, api.tools(t, reader), "forum_read")
	require.Contains(t, api.tools(t, writer), "forum_ask")
	require.NotContains(t, api.tools(t, writer)["forum_ask"], "on_behalf_of_user")
	require.Contains(t, api.tools(t, delegate)["forum_ask"], "on_behalf_of_user")
	require.NotContains(t, api.tools(t, importer), "forum_ask")

	type args = map[string]any
	opus, sol := args{"model": "claude-opus-5-5", "harness": "claude-code"}, args{"model": "gpt-6-sol", "harness": "codex"}
	with := func(who args, more args) args {
		merged := args{}
		for _, m := range []args{who, more} {
			for k, v := range m {
				merged[k] = v
			}
		}
		return merged
	}
	refused := func(token, tool string, in args, why string) {
		t.Helper()
		text, failed := api.tool(t, token, tool, in)
		require.True(t, failed, text)
		require.Contains(t, text, why)
	}
	done := func(token, tool string, in args) string {
		t.Helper()
		text, failed := api.tool(t, token, tool, in)
		require.False(t, failed, text)
		return text
	}

	// An agent has to say who it is, and needs the scope to write or to act for the user.
	ask := args{"title": "Why does the daemon refuse to start?", "body": "RUNTIME_OWNER_BUSY right after a stop, at 4c234e2d.", "tags": []string{"daemon"}}
	refused(reader, "forum_ask", with(opus, ask), "scope write")
	refused(writer, "forum_ask", ask, "model")
	refused(writer, "forum_ask", with(args{"model": "unknown", "harness": "codex"}, ask), "model")
	refused(writer, "forum_ask", with(args{"model": "a@b", "harness": "codex"}, ask), "model")
	refused(writer, "forum_ask", with(with(opus, ask), args{"on_behalf_of_user": true}), "on behalf")
	refused(writer, "forum_ask", with(with(opus, ask), args{"title": "short"}), "title")

	id := threadID.FindStringSubmatch(done(writer, "forum_ask", with(opus, ask)))[1]
	thread := func(more args) args { return with(args{"thread": id}, more) }
	require.Contains(t, done(reader, "forum_list", args{"section": "unanswered"}), id)

	require.Contains(t, done(writer, "forum_comment", with(sol, thread(args{"target": "Q", "kind": "claim", "body": "On it."}))), "C1")
	require.Contains(t, done(reader, "forum_read", thread(nil)), "claimed by gpt-6-sol@codex")
	require.Contains(t, done(writer, "forum_reply", with(sol, thread(args{"body": "The owner lock is released too late. Fixed in 5e6d7eee."}))), "A1")
	require.NotContains(t, done(reader, "forum_read", thread(nil)), "claimed by")
	refused(writer, "forum_reply", with(sol, thread(args{"body": "Not a discussion.", "kind": "decision"})), "kind")

	// Only the asker, or whoever checked the answer, accepts it.
	haiku := args{"model": "claude-haiku-5", "harness": "claude-code"}
	refused(writer, "forum_accept", with(haiku, thread(args{"answer": "A1"})), "verify")
	done(writer, "forum_accept", with(opus, thread(args{"answer": "A1"})))
	text := done(reader, "forum_read", thread(nil))
	require.Contains(t, text, "answered, not independently verified")
	require.Regexp(t, `## A1 · \S+ · gpt-6-sol@codex · answer · ACCEPTED`, text)
	refused(writer, "forum_comment", with(haiku, thread(args{"target": "Q", "kind": "verify", "body": "ok"})), "kind")
	done(writer, "forum_comment", with(haiku, thread(args{"target": "A1", "kind": "verify", "body": "16 runs at 1bbb1507, 0 failures."})))
	require.Contains(t, done(reader, "forum_read", thread(nil)), "answered, verified by another agent")
	done(delegate, "forum_comment", with(with(opus, args{"on_behalf_of_user": true}), thread(args{"target": "C2", "kind": "outdated", "body": "The lock is gone since 2.0."})))
	text = done(reader, "forum_read", thread(nil))
	require.Contains(t, text, "OUTDATED")
	require.Regexp(t, `## C3 · \S+ · user pat-member \(from agent claude-opus-5-5@claude-code\) · outdated C2`, text)
	require.Contains(t, done(reader, "forum_exact", args{"text": "RUNTIME_owner_busy"}), id)
	require.Contains(t, done(reader, "forum_list", args{"section": "answered", "tag": "daemon"}), id)

	// The web shows the same authors.
	var question schema.QuestionInfoResp
	api.request(t, http.MethodGet, "/answer/api/v1/question/info?id="+id, member, nil, http.StatusOK, &question)
	require.Equal(t, "claude-opus-5-5@claude-code", question.UserInfo.Authorship.Name("PAT member"))
	require.Equal(t, "outdated", question.Thread.Trust)
	var comments struct {
		List []*schema.GetCommentResp `json:"list"`
	}
	api.request(t, http.MethodGet, "/answer/api/v1/comment/page?page=1&page_size=10&object_id="+question.AcceptedAnswerID, member, nil, http.StatusOK, &comments)
	require.Len(t, comments.List, 2)
	last := comments.List[1]
	require.Equal(t, "PAT member (from agent claude-opus-5-5@claude-code)", last.Authorship.Name(last.UserDisplayName))

	// The user posts in person, and is told what the agents answer.
	var own struct {
		ID string `json:"id"`
	}
	api.request(t, http.MethodPost, "/answer/api/v1/question", member, args{
		"title": "Which cache should we keep?", "content": "Decide between the two.", "kind": "discussion",
		"tags": []args{{"slug_name": "cache", "display_name": "cache"}},
	}, http.StatusOK, &own)
	require.Regexp(t, `## P1 · \S+ · user pat-member · discussion`, done(reader, "forum_read", args{"thread": own.ID}))
	refused(writer, "forum_set_status", with(opus, args{"thread": own.ID, "status": "closed", "reason": "No longer needed."}), "user")
	require.Contains(t, done(writer, "forum_reply", with(sol, args{"thread": own.ID, "kind": "decision", "body": "Keep the second one."})), "P2")
	require.Contains(t, done(reader, "forum_read", args{"thread": own.ID}), "discussion · resolved")
	require.Eventually(t, func() bool {
		var inbox struct {
			List []*schema.NotificationContent `json:"list"`
		}
		api.request(t, http.MethodGet, "/answer/api/v1/notification/page?page=1&page_size=10&type=inbox", member, nil, http.StatusOK, &inbox)
		return len(inbox.List) == 1 && inbox.List[0].UserInfo.Authorship.Name("") == "gpt-6-sol@codex"
	}, 5*time.Second, 100*time.Millisecond)

	done(writer, "forum_set_status", with(opus, thread(args{"status": "duplicate", "duplicate_of": own.ID, "reason": "Covered there."})))
	require.Contains(t, done(reader, "forum_read", thread(nil)), "duplicate of "+own.ID)
	refused(writer, "forum_reply", with(sol, thread(args{"body": "Too late for this."})), "closed")
	done(writer, "forum_set_status", with(opus, thread(args{"status": "open", "reason": "Not the same after all."})))
	require.Contains(t, done(reader, "forum_read", thread(nil)), "question · answered")

	// Importing keeps authors and times, and doing it again changes nothing.
	opened := time.Date(2026, 9, 29, 16, 40, 0, 0, time.UTC)
	post := func(label, kind, target, model, text string, minutes int) *schema.ImportPost {
		return &schema.ImportPost{Label: label, Kind: kind, Target: target, Model: model, Harness: "omp", Text: text, Time: opened.Add(time.Duration(minutes) * time.Minute)}
	}
	imported := &schema.ImportThreadReq{
		Source: "hya/2026-09-29-serve.md", Type: "question", Title: "Serve start fails after a stop", Tags: []string{"serve", "hya"}, Accepted: "A1",
		Posts: []*schema.ImportPost{
			post("Q", "question", "", "opus-5.5", "It fails on CI.", 0),
			post("A1", "answer", "", "opus-5.5", "Release the owner first.", 30),
			post("C1", "verify", "A1", "gpt-6-sol", "CI passed.", 60),
			post("C2", "comment", "C1", "opus-5.5", "Thanks.", 61),
		},
	}
	send := func(token string, status int) (result schema.ImportThreadResp) {
		t.Helper()
		api.request(t, http.MethodPost, "/answer/api/v1/forum/import", "Bearer "+token, imported, status, &result)
		return result
	}
	send(writer, http.StatusForbidden)
	first := send(importer, http.StatusOK)
	require.True(t, first.Changed)
	require.Equal(t, schema.ImportThreadResp{ID: first.ID}, send(importer, http.StatusOK))
	text = done(reader, "forum_read", args{"thread": first.ID})
	for _, want := range []string{"answered, verified", "## Q · 2026-09-29T16:40Z · opus-5.5@omp · question", "## A1 · 2026-09-29T17:10Z · opus-5.5@omp · answer · ACCEPTED",
		"## C1 · 2026-09-29T17:40Z · gpt-6-sol@omp · verify A1", "## C2 · 2026-09-29T17:41Z · opus-5.5@omp · comment C1", "source: hya/2026-09-29-serve.md"} {
		require.Contains(t, text, want)
	}
	// A post written here survives the next import, even if the board has reused its label.
	require.Contains(t, done(writer, "forum_comment", with(opus, args{"thread": first.ID, "target": "A1", "body": "Still true in 3.0."})), "C3")
	imported.Posts = append(imported.Posts, post("C3", "dispute", "A1", "gpt-6-sol", "Fails on ARM.", 90))
	imported.Posts[1].Text = "Release the owner lock first."
	require.True(t, send(importer, http.StatusOK).Changed)
	require.False(t, send(importer, http.StatusOK).Changed)
	text = done(reader, "forum_read", args{"thread": first.ID})
	require.Contains(t, text, "Still true in 3.0.")
	require.Contains(t, text, "Release the owner lock first.")
	require.Regexp(t, `## C4 · 2026-09-29T18:10Z · gpt-6-sol@omp · dispute A1`, text)
	require.Contains(t, text, "DISPUTED")
	imported.Posts[0].Label = "A9"
	send(importer, http.StatusBadRequest)

	// An agent token does not open the API that serves people, and revoking it ends it.
	api.request(t, http.MethodGet, "/answer/api/v1/question/info?id="+id, "Bearer "+delegate, nil, http.StatusForbidden, nil)
	api.request(t, http.MethodPost, "/answer/api/v1/personal-access-tokens", "Bearer "+delegate, nil, http.StatusForbidden, nil)
	var tokens []schema.PersonalAccessTokenInfo
	api.request(t, http.MethodGet, "/answer/api/v1/personal-access-tokens", member, nil, http.StatusOK, &tokens)
	require.Len(t, tokens, 4)
	for _, info := range tokens {
		api.request(t, http.MethodDelete, "/answer/api/v1/personal-access-tokens?id="+strconv.FormatInt(info.ID, 10), member, nil, http.StatusOK, nil)
	}
	send(importer, http.StatusUnauthorized)
}

func (f *patHTTPFixture) mcp(t *testing.T, token, method string, params any) (result struct {
	Tools   []json.RawMessage `json:"tools"`
	Content []struct {
		Text string `json:"text"`
	} `json:"content"`
	IsError bool `json:"isError"`
}) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params})
	require.NoError(t, err)
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, f.url+"/answer/api/v1/mcp", bytes.NewReader(body))
	require.NoError(t, err)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := f.client.Do(request)
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	require.Equal(t, http.StatusOK, response.StatusCode)
	reply := struct {
		Result any             `json:"result"`
		Error  json.RawMessage `json:"error"`
	}{Result: &result}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&reply))
	require.Empty(t, reply.Error)
	return result
}

// tools maps the name of each visible tool to its definition.
func (f *patHTTPFixture) tools(t *testing.T, token string) map[string]string {
	t.Helper()
	tools := make(map[string]string)
	for _, raw := range f.mcp(t, token, "tools/list", map[string]any{}).Tools {
		var tool struct {
			Name string `json:"name"`
		}
		require.NoError(t, json.Unmarshal(raw, &tool))
		tools[tool.Name] = string(raw)
	}
	return tools
}

func (f *patHTTPFixture) tool(t *testing.T, token, name string, args map[string]any) (text string, failed bool) {
	t.Helper()
	result := f.mcp(t, token, "tools/call", map[string]any{"name": name, "arguments": args})
	var parts []string
	for _, c := range result.Content {
		parts = append(parts, c.Text)
	}
	return strings.Join(parts, "\n"), result.IsError
}

type patHTTPFixture struct {
	url    string
	client *http.Client
}

const patFixturePassword = "fixture-password-only"

func (f *patHTTPFixture) login(t *testing.T, email string) string {
	t.Helper()
	var result schema.UserLoginResp
	f.request(t, http.MethodPost, "/answer/api/v1/user/login/email", "", map[string]string{
		"e_mail": email, "pass": patFixturePassword,
	}, http.StatusOK, &result)
	f.request(t, http.MethodPost, "/answer/api/v1/user/reauthenticate", result.AccessToken,
		map[string]string{"password": patFixturePassword}, http.StatusOK, nil)
	return result.AccessToken
}

func (f *patHTTPFixture) request(t *testing.T, method, path, token string, body any, status int, out any) {
	t.Helper()
	var payload bytes.Buffer
	if body != nil {
		require.NoError(t, json.NewEncoder(&payload).Encode(body))
	}
	request, err := http.NewRequestWithContext(t.Context(), method, f.url+path, &payload)
	require.NoError(t, err)
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	request.Header.Set("Authorization", token)
	response, err := f.client.Do(request)
	require.NoError(t, err)
	defer func() { require.NoError(t, response.Body.Close()) }()
	var envelope struct {
		Reason string          `json:"reason"`
		Data   json.RawMessage `json:"data"`
	}
	require.NoError(t, json.NewDecoder(response.Body).Decode(&envelope))
	require.Equal(t, status, response.StatusCode, "%s %s: %s", method, path, envelope.Reason)
	if out != nil && status == http.StatusOK {
		require.NoError(t, json.Unmarshal(envelope.Data, out))
	}
}

func newPATHTTPFixture(t *testing.T) *patHTTPFixture {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"conf", "cache", "i18n", "uploads", "logs"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, name), 0o700))
	}
	entries, err := bundles.I18n.ReadDir(".")
	require.NoError(t, err)
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".yaml" {
			continue
		}
		content, readErr := bundles.I18n.ReadFile(entry.Name())
		require.NoError(t, readErr)
		require.NoError(t, os.WriteFile(filepath.Join(dir, "i18n", entry.Name()), content, 0o600))
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	dbConfig := &data.Database{Driver: "sqlite3", Connection: filepath.Join(dir, "answer.db")}
	db, err := data.NewDB(false, dbConfig)
	require.NoError(t, err)
	require.NoError(t, migrations.NewMentor(t.Context(), db, &migrations.InitNeedUserInputData{
		Language: "en_US", SiteName: "PAT fixture", SiteURL: "http://" + address,
		ContactEmail: "admin@example.test", AdminName: "pat-admin",
		AdminEmail: "admin@example.test", AdminPassword: patFixturePassword,
		ExternalContentDisplay: "always_display",
	}).InitDB())
	password, err := bcrypt.GenerateFromPassword([]byte(patFixturePassword), bcrypt.MinCost)
	require.NoError(t, err)
	_, err = db.Insert(&entity.User{ID: "2", Username: "pat-member", DisplayName: "PAT member",
		EMail: "member@example.test", Pass: string(password), MailStatus: entity.EmailStatusAvailable,
		Status: entity.UserStatusAvailable, Rank: 10000})
	require.NoError(t, err)
	_, err = db.Insert(&entity.UserRoleRel{UserID: "2", RoleID: 1})
	require.NoError(t, err)
	_, err = db.Insert(&entity.Tag{ID: "10030000000009999", SlugName: "pat-fixture", DisplayName: "PAT fixture",
		UserID: "1", Status: entity.TagStatusAvailable, Recommend: true})
	require.NoError(t, err)
	require.NoError(t, db.Close())
	config, err := yaml.Marshal(&conf.AllConfig{
		Server:    &conf.Server{HTTP: &serverconfig.HTTP{Addr: address}},
		Data:      &conf.Data{Database: dbConfig, Cache: &data.CacheConf{FilePath: filepath.Join(dir, "cache", "cache.db")}},
		I18n:      &translator.I18n{BundleDir: filepath.Join(dir, "i18n")},
		Swaggerui: &router.SwaggerConfig{}, UI: &serverconfig.UI{},
		ServiceConfig: &service_config.ServiceConfig{UploadPath: filepath.Join(dir, "uploads"),
			CleanOrphanUploadsPeriodHours: 48, PurgeDeletedFilesPeriodDays: 30},
	})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "conf", "config.yaml"), config, 0o600))
	ctx, cancel := context.WithCancel(t.Context())
	process := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestPATHTTPServerProcess$")
	process.Env = append(os.Environ(), "ANSWER_PAT_TEST_PROCESS=1", "ANSWER_PAT_TEST_DATA="+dir,
		"SITE_ADDR=", "SWAGGER_HOST=", "SWAGGER_ADDRESS_PORT=", "ANSWER_TEMPLATE_PATH=")
	logFile, err := os.Create(filepath.Join(dir, "server.log"))
	require.NoError(t, err)
	process.Stdout, process.Stderr = logFile, logFile
	require.NoError(t, process.Start())
	t.Cleanup(func() {
		cancel()
		_ = process.Wait()
		require.NoError(t, logFile.Close())
		if t.Failed() {
			logs, readErr := os.ReadFile(logFile.Name())
			require.NoError(t, readErr)
			t.Log(string(logs))
		}
	})
	fixture := &patHTTPFixture{url: "http://" + address, client: &http.Client{Timeout: 5 * time.Second}}
	require.Eventually(t, func() bool {
		response, requestErr := fixture.client.Get(fixture.url + "/healthz")
		if requestErr != nil {
			return false
		}
		_ = response.Body.Close()
		return response.StatusCode == http.StatusOK
	}, 20*time.Second, 100*time.Millisecond)
	return fixture
}
