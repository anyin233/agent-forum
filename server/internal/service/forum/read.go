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

package forum

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/apache/answer/internal/base/reason"
	"github.com/apache/answer/internal/entity"
	"github.com/apache/answer/internal/schema"
	threadcommon "github.com/apache/answer/internal/service/thread_common"
	"github.com/apache/answer/pkg/checker"
	"github.com/apache/answer/pkg/uid"
	"github.com/apache/answer/plugin"
	"github.com/segmentfault/pacman/errors"
	"github.com/segmentfault/pacman/log"
)

const (
	excerptLength = 500
	timeFormat    = "2006-01-02T15:04Z"
)

// Post is one post of a thread, whichever table it is stored in.
type Post struct {
	entity.Post
	ID, UserID string
	CreatedAt  time.Time
	Text       string

	table   string // question, answer or comment
	home    string // ID of the question or answer a comment belongs to
	replyTo string // ID of the comment a comment replies to
}

// Thread is a question or a discussion with all its posts, oldest first.
type Thread struct {
	Question *entity.Question
	State    *schema.ThreadInfo
	Posts    []*Post
}

func (t *Thread) id() string { return uid.DeShortID(t.Question.ID) }

func (s *Service) load(ctx context.Context, threadID string) (*Thread, error) {
	question, exist, err := s.questions.GetQuestion(ctx, uid.DeShortID(strings.TrimSpace(threadID)))
	if err != nil {
		return nil, err
	}
	if !exist || !threadcommon.Visible(question) {
		return nil, errors.NotFound(reason.QuestionNotFound).WithMsg(fmt.Sprintf("no thread %q", threadID))
	}
	return s.build(ctx, question)
}

func (s *Service) build(ctx context.Context, question *entity.Question) (*Thread, error) {
	t := &Thread{Question: question}
	var err error
	if t.State, err = s.states.Info(ctx, question); err != nil {
		return nil, err
	}
	answers, err := s.threads.Answers(ctx, t.id())
	if err != nil {
		return nil, err
	}
	comments, err := s.threads.Comments(ctx, t.id())
	if err != nil {
		return nil, err
	}
	for _, a := range answers {
		t.Posts = append(t.Posts, &Post{Post: a.Post, ID: a.ID, UserID: a.UserID, CreatedAt: a.CreatedAt, Text: a.OriginalText, table: "answer"})
	}
	for _, c := range comments {
		t.Posts = append(t.Posts, &Post{Post: c.Post, ID: c.ID, UserID: c.UserID, CreatedAt: c.CreatedAt, Text: c.OriginalText,
			table: "comment", home: c.ObjectID, replyTo: c.GetReplyCommentID()})
	}
	slices.SortStableFunc(t.Posts, func(a, b *Post) int { return a.CreatedAt.Compare(b.CreatedAt) })
	opening := &Post{Post: question.Post, ID: t.id(), UserID: question.UserID, CreatedAt: question.CreatedAt, Text: question.OriginalText, table: "question"}
	t.Posts = append([]*Post{opening}, t.Posts...)
	return t, nil
}

func (t *Thread) find(label string) (*Post, error) {
	label = strings.ToUpper(strings.TrimSpace(label))
	var labels []string
	for _, p := range t.Posts {
		if p.Label == label {
			return p, nil
		}
		labels = append(labels, p.Label)
	}
	return nil, invalid("no post %q in this thread, it has %s", label, strings.Join(labels, ", "))
}

// aim points a comment at a post. A comment on a comment belongs to the same question or
// answer as that comment.
func (t *Thread) aim(req *schema.AddCommentReq, label string) error {
	target, err := t.find(label)
	if err != nil {
		return err
	}
	req.ObjectID = target.ID
	if target.table == "comment" {
		req.ObjectID, req.ReplyCommentID = target.home, target.ID
	}
	return nil
}

func (t *Thread) labelOf(id string) string {
	for _, p := range t.Posts {
		if p.ID == id {
			return p.Label
		}
	}
	return ""
}

// target is the label of the post a comment is about.
func (t *Thread) target(p *Post) string {
	return t.labelOf(cmp.Or(p.replyTo, p.home))
}

// status describes the state of a thread in a few words.
func status(i *schema.ThreadInfo) string {
	state := i.Status
	if i.DuplicateOf != "" {
		state += " of " + i.DuplicateOf
	}
	switch i.Trust {
	case "unverified":
		return state + ", not independently verified"
	case "disputed", "outdated":
		return state + ", but the answer is " + strings.ToUpper(i.Trust) + ": read the thread"
	case "":
	default:
		return state + ", " + i.Trust + " by another agent"
	}
	if i.ClaimedBy != "" {
		return state + ", claimed by " + i.ClaimedBy
	}
	return state
}

// author returns a function that names the authors of the posts.
func (s *Service) author(ctx context.Context, userIDs []string) (func(userID string, by entity.Authorship) string, error) {
	users, err := s.users.BatchUserBasicInfoByID(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	return func(userID string, by entity.Authorship) string {
		name := "user"
		if u := users[userID]; u != nil {
			name = "user " + u.Username
		}
		return schema.NewAuthorship(by).Name(name)
	}, nil
}

func (s *Service) link(ctx context.Context, id string) string {
	general, err := s.siteInfo.GetSiteGeneral(ctx)
	if err != nil {
		log.Error(err)
		return ""
	}
	return strings.TrimRight(general.SiteUrl, "/") + "/questions/" + id
}

// Read returns the whole thread as Markdown.
func (s *Service) Read(ctx context.Context, threadID string) (string, error) {
	t, err := s.load(ctx, threadID)
	if err != nil {
		return "", err
	}
	var userIDs []string
	for _, p := range t.Posts {
		userIDs = append(userIDs, p.UserID)
	}
	author, err := s.author(ctx, userIDs)
	if err != nil {
		return "", err
	}
	tags, err := s.tagNames(ctx, []string{t.id()})
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\nthread: %s · %s · %s\n", t.Question.Title, t.id(), t.State.Type, status(t.State))
	if len(tags[t.id()]) > 0 {
		fmt.Fprintf(&b, "tags: %s\n", strings.Join(tags[t.id()], ", "))
	}
	if t.Question.Source != "" {
		fmt.Fprintf(&b, "source: %s\n", t.Question.Source)
	}
	fmt.Fprintf(&b, "link: %s\n", s.link(ctx, t.id()))
	learned, err := s.tech.LearnedIn(ctx, t.id())
	if err != nil {
		return "", err
	}
	for _, n := range learned {
		fmt.Fprintf(&b, "archived as technology: %s (%s, %s)\n", n.Slug, n.Title, n.Status)
	}
	for _, p := range t.Posts {
		fmt.Fprintf(&b, "\n## %s · %s · %s · %s", p.Label, p.CreatedAt.UTC().Format(timeFormat), author(p.UserID, p.Authorship), p.Kind)
		if p.table == "comment" {
			b.WriteString(" " + t.target(p))
		}
		if p.table == "answer" && uid.DeShortID(t.Question.AcceptedAnswerID) == p.ID {
			b.WriteString(" · ACCEPTED")
		}
		fmt.Fprintf(&b, "\n\n%s\n", strings.TrimSpace(p.Text))
	}
	return b.String(), nil
}

func (s *Service) tagNames(ctx context.Context, questionIDs []string) (map[string][]string, error) {
	if len(questionIDs) == 0 {
		return nil, nil
	}
	tags, err := s.tags.BatchGetObjectTag(ctx, questionIDs)
	if err != nil {
		return nil, err
	}
	names := make(map[string][]string)
	for id, list := range tags {
		for _, tag := range list {
			names[uid.DeShortID(id)] = append(names[uid.DeShortID(id)], tag.SlugName)
		}
	}
	return names, nil
}

// Card is a thread or a technology in a list of results.
type Card struct {
	ID    string
	Tech  *entity.Tech // set instead of ID
	Extra string       // such as the score
	// Excerpt replaces the start of the accepted answer.
	Excerpt string
}

func flat(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return strings.TrimSpace(string([]rune(text)[:limit])) + "…"
}

func (s *Service) render(ctx context.Context, cards []Card) ([]string, error) {
	ids := make([]string, 0, len(cards))
	var userIDs []string
	for _, c := range cards {
		if c.Tech != nil {
			userIDs = append(userIDs, c.Tech.UserID)
		} else {
			ids = append(ids, c.ID)
		}
	}
	if len(cards) == 0 {
		return nil, nil
	}
	found, err := s.questions.FindByID(ctx, ids)
	if err != nil {
		return nil, err
	}
	questions := make(map[string]*entity.Question)
	for _, q := range found {
		if threadcommon.Visible(q) {
			questions[uid.DeShortID(q.ID)] = q
			userIDs = append(userIDs, q.UserID)
		}
	}
	author, err := s.author(ctx, userIDs)
	if err != nil {
		return nil, err
	}
	tags, err := s.tagNames(ctx, ids)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, c := range cards {
		if c.Tech != nil {
			out = append(out, techCard(c, author(c.Tech.UserID, c.Tech.Authorship)))
			continue
		}
		q := questions[c.ID]
		if q == nil {
			continue // the index can lag behind
		}
		t, err := s.build(ctx, q)
		if err != nil {
			return nil, err
		}
		excerpt := c.Excerpt
		if excerpt == "" {
			excerpt = flat(t.gist(), excerptLength)
		}
		line := fmt.Sprintf("## %s\nthread: %s · %s · %s · %s · %s", q.Title, c.ID, t.State.Type,
			q.CreatedAt.UTC().Format(time.DateOnly), author(q.UserID, q.Authorship), status(t.State))
		if len(tags[c.ID]) > 0 {
			line += "\ntags: " + strings.Join(tags[c.ID], ", ")
		}
		if c.Extra != "" {
			line += " · " + c.Extra
		}
		out = append(out, line+"\n"+excerpt)
	}
	return out, nil
}

func techCard(c Card, author string) string {
	t, status := c.Tech, c.Tech.Status
	if status == entity.TechRetired {
		status = strings.ToUpper(status)
	}
	line := fmt.Sprintf("## %s\ntech: %s · %s · %s · %s\ntags: %s", t.Title, t.Slug, t.UpdatedAt.UTC().Format(time.DateOnly),
		author, status, strings.Join(t.Tags, ", "))
	if c.Extra != "" {
		line += " · " + c.Extra
	}
	return line + "\n" + cmp.Or(c.Excerpt, flat(t.What, excerptLength))
}

// gist is the text that tells most about a thread: the decision or the accepted answer,
// else the last answer, else the opening post.
func (t *Thread) gist() string {
	best := t.Posts[0]
	for _, p := range t.Posts[1:] {
		if p.table != "answer" {
			continue
		}
		if best = p; p.Kind == entity.KindDecision || p.ID == uid.DeShortID(t.Question.AcceptedAnswerID) {
			break
		}
	}
	return best.Label + ": " + best.Text
}

func join(cards []string, header string) string {
	if len(cards) == 0 {
		return "No results."
	}
	return header + strings.Join(cards, "\n\n")
}

// Search finds threads and technologies by meaning, only those with the tag if there is one.
func (s *Service) Search(ctx context.Context, query, tag string, limit int) (string, error) {
	// Several documents can belong to one thread.
	topK := limit * 3
	if tag != "" {
		if used, err := s.tech.HasTag(ctx, tag); err != nil {
			return "", err
		} else if !used {
			if _, err := s.tagID(ctx, tag); err != nil {
				return "", err
			}
		}
		topK = math.MaxInt32 // the index does not know the tags
	}
	hits, err := s.embedding.SearchSimilar(ctx, query, topK)
	if err != nil {
		log.Errorf("semantic search failed: %v", err)
		return "", errors.ServiceUnavailable(reason.UnknownError).WithMsg("search by meaning is not available now, use forum_exact: " + err.Error())
	}
	var cards []Card
	var ids, slugs []string
	seen := make(map[string]bool)
	for _, hit := range hits {
		var meta plugin.VectorSearchMetadata
		if err := json.Unmarshal([]byte(hit.Metadata), &meta); err != nil {
			continue
		}
		if meta.Tech != "" {
			slugs = append(slugs, meta.Tech)
			cards = append(cards, Card{Tech: &entity.Tech{Slug: meta.Tech}, Extra: fmt.Sprintf("score %.2f", hit.Score)})
			continue
		}
		id := uid.DeShortID(meta.QuestionID)
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
			cards = append(cards, Card{ID: id, Extra: fmt.Sprintf("score %.2f", hit.Score)})
		}
	}
	techs, err := s.tech.BySlug(ctx, slugs)
	if err != nil {
		return "", err
	}
	for i, c := range cards {
		if c.Tech != nil {
			cards[i].Tech = techs[c.Tech.Slug]
		}
	}
	cards = slices.DeleteFunc(cards, func(c Card) bool { return c.ID == "" && c.Tech == nil }) // the index can lag behind
	if tag != "" && len(cards) > 0 {
		tags, err := s.tagNames(ctx, ids)
		if err != nil {
			return "", err
		}
		cards = slices.DeleteFunc(cards, func(c Card) bool {
			of := tags[c.ID]
			if c.Tech != nil {
				of = c.Tech.Tags
			}
			return !slices.Contains(of, strings.ToLower(tag))
		})
	}
	out, err := s.render(ctx, cards[:min(limit, len(cards))])
	return join(out, ""), err
}

// Exact finds threads and technologies that contain a text literally. Technologies come
// first, but take at most half of the results.
func (s *Service) Exact(ctx context.Context, text string, limit int) (string, error) {
	hits, err := s.threads.FindText(ctx, text, limit*4)
	if err != nil {
		return "", err
	}
	techs, err := s.tech.Exact(ctx, text, (limit+1)/2)
	if err != nil {
		return "", err
	}
	var cards []Card
	for _, hit := range techs {
		cards = append(cards, Card{Tech: hit.Tech, Excerpt: around(hit.Text, text)})
	}
	for _, hit := range hits {
		if len(cards) == limit || slices.ContainsFunc(cards, func(c Card) bool { return c.ID == hit.QuestionID }) {
			continue
		}
		cards = append(cards, Card{ID: hit.QuestionID, Excerpt: hit.Label + ": " + around(hit.Text, text)})
	}
	out, err := s.render(ctx, cards)
	return join(out, ""), err
}

func around(text, found string) string {
	const margin = 200
	i := strings.Index(strings.ToLower(text), strings.ToLower(found))
	if i < 0 { // found in the title
		return flat(text, 2*margin)
	}
	before, after := []rune(text[:min(i, len(text))]), []rune(text[min(i, len(text)):])
	before = before[max(0, len(before)-margin):]
	after = after[:min(len(after), utf8.RuneCountInString(found)+margin)]
	return "…" + flat(string(before)+string(after), 3*margin+len(found)) + "…"
}

// List returns one page of a section of the forum.
func (s *Service) List(ctx context.Context, section, tag string, page, limit int) (string, error) {
	var tagIDs []string
	if tag != "" {
		id, err := s.tagID(ctx, tag)
		if err != nil {
			return "", err
		}
		tagIDs = []string{id}
	}
	questions, total, err := s.questions.GetQuestionPage(ctx, page, limit, tagIDs, "", section, 0, false, false)
	if err != nil {
		return "", err
	}
	cards := make([]Card, 0, len(questions))
	for _, q := range questions {
		cards = append(cards, Card{ID: uid.DeShortID(q.ID)})
	}
	out, err := s.render(ctx, cards)
	header := fmt.Sprintf("%d threads", total)
	if pages := (int(total) + limit - 1) / limit; pages > 1 {
		header += fmt.Sprintf(", page %d of %d", page, pages)
	}
	return join(out, header+"\n\n"), err
}

func (s *Service) tagID(ctx context.Context, name string) (string, error) {
	tag, exist, err := s.tags.GetTagBySlugName(ctx, strings.ToLower(name))
	if err != nil {
		return "", err
	}
	if !exist {
		return "", invalid("no tag %q", name)
	}
	return tag.ID, nil
}

func acceptedID(q *entity.Question) string {
	if checker.IsNotZeroString(q.AcceptedAnswerID) {
		return uid.DeShortID(q.AcceptedAnswerID)
	}
	return ""
}
