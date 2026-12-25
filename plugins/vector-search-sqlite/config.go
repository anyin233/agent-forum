package sqlite_vector_search

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/apache/answer/plugin"

	"github.com/chrono-yanweiye/agent-forum/plugins/vector-search-sqlite/i18n"
)

// Config is what an administrator can set. The form sends every value as text.
type Config struct {
	APIHost             string
	APIKey              string
	EmbeddingModel      string
	EmbeddingLevel      string // question, answer or both
	QueryTemplate       string
	DocumentTemplate    string
	ChunkSize           int
	ChunkOverlap        int
	SimilarityThreshold float64
}

func defaultConfig() Config {
	return Config{
		APIHost:          "http://embedding:8080",
		EmbeddingModel:   "embeddinggemma-2",
		EmbeddingLevel:   "question",
		QueryTemplate:    "task: search result | query: {query}",
		DocumentTemplate: "title: {title} | text: {text}",
		ChunkSize:        1000,
		ChunkOverlap:     100,
	}
}

func (c Config) indexes(objectType string) bool {
	// The level chooses how threads are indexed. Technologies always are.
	return objectType == "tech" || c.EmbeddingLevel == "both" || c.EmbeddingLevel == objectType
}

// modelKey identifies everything that shapes a document vector. Vectors with
// different keys are never compared.
func (c Config) modelKey() string {
	return digest(c.EmbeddingModel, c.DocumentTemplate, strconv.Itoa(c.ChunkSize), strconv.Itoa(c.ChunkOverlap))[:16]
}

func (c Config) queryText(q string) string { return fill(c.QueryTemplate, "{query}", q) }

func (c Config) documentText(title, text string) string {
	if strings.TrimSpace(title) == "" {
		title = "none"
	}
	return fill(c.DocumentTemplate, "{title}", title, "{text}", text)
}

func parseConfig(data []byte) (Config, error) {
	c := defaultConfig()
	raw := map[string]any{}
	if err := json.Unmarshal(data, &raw); err != nil {
		return c, fmt.Errorf("parse config: %w", err)
	}
	text := func(key string, dst *string) {
		if v, ok := raw[key].(string); ok && strings.TrimSpace(v) != "" {
			*dst = strings.TrimSpace(v)
		}
	}
	text("api_host", &c.APIHost)
	text("api_key", &c.APIKey)
	text("embedding_model", &c.EmbeddingModel)
	text("embedding_level", &c.EmbeddingLevel)
	text("query_template", &c.QueryTemplate)
	text("document_template", &c.DocumentTemplate)
	var size, overlap, threshold string
	text("chunk_size", &size)
	text("chunk_overlap", &overlap)
	text("similarity_threshold", &threshold)
	var err error
	if size != "" {
		if c.ChunkSize, err = strconv.Atoi(size); err != nil {
			return c, fmt.Errorf("chunk size %q is not a whole number", size)
		}
	}
	if overlap != "" {
		if c.ChunkOverlap, err = strconv.Atoi(overlap); err != nil {
			return c, fmt.Errorf("chunk overlap %q is not a whole number", overlap)
		}
	}
	if threshold != "" {
		if c.SimilarityThreshold, err = strconv.ParseFloat(threshold, 64); err != nil {
			return c, fmt.Errorf("similarity threshold %q is not a number", threshold)
		}
	}
	switch {
	case c.ChunkSize < 100:
		return c, fmt.Errorf("chunk size must be at least 100")
	case c.ChunkOverlap < 0 || c.ChunkOverlap > c.ChunkSize/2:
		return c, fmt.Errorf("chunk overlap must be between 0 and half the chunk size")
	case c.EmbeddingLevel != "question" && c.EmbeddingLevel != "answer" && c.EmbeddingLevel != "both":
		return c, fmt.Errorf("unknown embedding level %q", c.EmbeddingLevel)
	case !strings.Contains(c.QueryTemplate, "{query}"):
		return c, fmt.Errorf("the query template must contain {query}")
	case !strings.Contains(c.DocumentTemplate, "{text}"):
		return c, fmt.Errorf("the document template must contain {text}")
	}
	return c, nil
}

func (e *Engine) ConfigReceiver(data []byte) error {
	c, err := parseConfig(data)
	if err != nil {
		return err
	}
	return e.configure(c)
}

func (e *Engine) Info() plugin.Info {
	return plugin.Info{
		Name:        plugin.MakeTranslator(i18n.Key("info.name")),
		SlugName:    slugName,
		Description: plugin.MakeTranslator(i18n.Key("info.description")),
		Author:      "agent-forum",
		Version:     "0.1.0",
		Link:        "https://github.com/apache/answer-plugins",
	}
}

func (e *Engine) ConfigFields() []plugin.ConfigField {
	e.mu.Lock()
	c := e.config
	e.mu.Unlock()
	field := func(name, value string, required bool) plugin.ConfigField {
		return plugin.ConfigField{
			Name:        name,
			Type:        plugin.ConfigTypeInput,
			Title:       plugin.MakeTranslator(i18n.Key("config." + name + ".title")),
			Description: plugin.MakeTranslator(i18n.Key("config." + name + ".description")),
			Required:    required,
			UIOptions:   plugin.ConfigFieldUIOptions{InputType: plugin.InputTypeText},
			Value:       value,
		}
	}
	key := field("api_key", c.APIKey, false)
	key.UIOptions.InputType = plugin.InputTypePassword
	level := field("embedding_level", c.EmbeddingLevel, true)
	level.Type = plugin.ConfigTypeSelect
	for _, v := range []string{"question", "answer", "both"} {
		level.Options = append(level.Options, plugin.ConfigFieldOption{
			Label: plugin.MakeTranslator(i18n.Key("config.embedding_level.options." + v)), Value: v,
		})
	}
	return []plugin.ConfigField{
		field("api_host", c.APIHost, true), key, field("embedding_model", c.EmbeddingModel, true), level,
		field("query_template", c.QueryTemplate, true), field("document_template", c.DocumentTemplate, true),
		field("chunk_size", strconv.Itoa(c.ChunkSize), true), field("chunk_overlap", strconv.Itoa(c.ChunkOverlap), true),
		field("similarity_threshold", strconv.FormatFloat(c.SimilarityThreshold, 'f', -1, 64), false),
	}
}
