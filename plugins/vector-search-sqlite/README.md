# SQLite vector search for Apache Answer

Semantic search without a vector database. Vectors live in `/data/vectors.db`
(`VECTOR_SQLITE_PATH` overrides it) and are searched in memory. Embeddings come from any
OpenAI-compatible server. Built into the server in this
repository.

- **Restarts are cheap.** At startup and after a config save the index is compared with the
  database by content hash. Only differences are embedded.
- **Long threads are cut into chunks** and rank by their best chunk. After an edit only the
  chunks whose text changed are embedded again.
- **Models never mix.** Vectors are tied to model name, document template and chunk settings.
  Changing any of these rebuilds the index in the background. A fingerprint also catches a
  server that starts returning different vectors under the same model name.
- **One worker** embeds one chunk at a time, so queries wait for at most one chunk even on a
  single core. Edits within two seconds are embedded once.
- **Outages heal.** If the embedding server is down, indexing retries with growing pauses.

While an index is being built, searches use what is ready and log a warning. With nothing
ready yet they return an error instead of an empty result.

After enabling the plugin, save its configuration once and restart Answer: Answer only offers
`semantic_search` over MCP if the plugin was enabled at startup.

The defaults fit EmbeddingGemma 2. Other models need their own query and document templates.

## Tests

The plugin is compiled into the server in this repository and tested against its source:

```bash
cd plugins/vector-search-sqlite && go test -race ./...
```
