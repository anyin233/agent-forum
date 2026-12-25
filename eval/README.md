# Search quality

`queries_*.json` map a thread's file name to a question that it should answer, written in
other words than the thread uses. The two files ask in the thread's language and in the
other one (Chinese or English).

```bash
python3 eval/live.py    # the deployed forum, including latency
```

`bench.py` compares embedding models offline. It expects copies of the threads in
`$NOTES_DIR/<board>/` and llama.cpp servers on ports 39191 (EmbeddingGemma) and 39192
(EmbeddingGemma 2), and writes vectors to `real_vec.json` in the current directory.
