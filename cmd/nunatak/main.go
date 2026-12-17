// Command nunatak is an offline question-answering assistant for polar field
// teams. It answers from a local PDF library through a local Ollama model
// and cites document and page for every answer.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/embed"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/llm"
	"github.com/pritam-ago/nunatak/internal/ollama"
	"github.com/pritam-ago/nunatak/internal/sysmem"
)

const usage = `Nunatak: offline answers from a polar field library.

Usage:
  nunatak ingest  [--library ./library] [--lang en]
  nunatak serve   [--port 8080] [--host 127.0.0.1] [--station http://host:9000]
  nunatak ask     "question" [--json] [--retrieve-only]
  nunatak eval    [--file eval/questions.json] [--out eval/results.md] [--ablation]
  nunatak tune    [--file eval/questions.json]
  nunatak bench   [--file eval/questions.json] [--random 200]
  nunatak station --library ./station-library [--port 9000]
  nunatak sync    --from http://host:9000 [--library ./library]

Common flags (some also set by environment variables):
  --ollama URL          Ollama server     (NUNATAK_OLLAMA_URL, default http://localhost:11434)
  --chat-model NAME     answer model      (NUNATAK_CHAT_MODEL, default qwen3:8b)
  --embed-model NAME    embedding model   (NUNATAK_EMBED_MODEL, default nomic-embed-text)
  --keep-alive DUR      how long Ollama keeps models loaded (NUNATAK_KEEP_ALIVE, default 30m)
  --index PATH          index file        (NUNATAK_INDEX, default data/index.json)
  --vector-index KIND   hnsw or brute     (default hnsw)
  --gate-pass X         gate: pass on cosine alone at or above X
  --gate-floor X        gate: refuse below X
  --gate-bm25 X         gate: in between, pass if lists agree and BM25/term >= X
  --min-score X         alias for --gate-pass
  --expand              rewrite borderline questions with the LLM (default true)
  --expand-band X       borderline = within X below --gate-pass (default 0.10)
  --synonyms PATH       BM25 synonyms     (default data/synonyms.json)
  --top-k N             passages sent to the model (default 5)

Run "nunatak <command> -h" for a command's flags.
`

func main() {
	log.SetFlags(log.Ltime)
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	cmds := map[string]func(context.Context, []string) error{
		"ingest":  runIngest,
		"serve":   runServe,
		"ask":     runAsk,
		"eval":    runEval,
		"tune":    runTune,
		"bench":   runBench,
		"station": runStation,
		"sync":    runSync,
	}
	cmd, args := os.Args[1], os.Args[2:]
	if cmd == "help" || cmd == "-h" || cmd == "--help" {
		fmt.Print(usage)
		return
	}
	run, ok := cmds[cmd]
	if !ok {
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err := run(ctx, args); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// config holds the flags shared by every command.
type config struct {
	OllamaURL   string
	ChatModel   string
	EmbedModel  string
	KeepAlive   string
	IndexPath   string
	VectorIndex string
	Gate        answer.Gate
	Expand      bool
	ExpandBand  float64
	Synonyms    string
	Library     string
	TopK        int
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envFloat(key string, def float64) float64 {
	if v := os.Getenv(key); v != "" {
		if f, err := strconv.ParseFloat(v, 64); err == nil {
			return f
		}
		log.Printf("ignoring %s=%q: not a number", key, v)
	}
	return def
}

func commonFlags(fs *flag.FlagSet) *config {
	c := &config{Gate: answer.DefaultGate}
	fs.StringVar(&c.OllamaURL, "ollama", env("NUNATAK_OLLAMA_URL", ollama.DefaultURL), "Ollama server URL")
	fs.StringVar(&c.ChatModel, "chat-model", env("NUNATAK_CHAT_MODEL", "qwen3:8b"), "Ollama model for answers")
	fs.StringVar(&c.EmbedModel, "embed-model", env("NUNATAK_EMBED_MODEL", "nomic-embed-text"), "Ollama model for embeddings")
	fs.StringVar(&c.KeepAlive, "keep-alive", env("NUNATAK_KEEP_ALIVE", "30m"), "how long Ollama keeps models loaded after a call (e.g. 30m, 0 to unload at once)")
	fs.StringVar(&c.IndexPath, "index", env("NUNATAK_INDEX", filepath.Join("data", "index.json")), "index file")
	fs.StringVar(&c.VectorIndex, "vector-index", defaultVectorIndex, "vector index: hnsw or brute")
	fs.Float64Var(&c.Gate.Pass, "gate-pass", envFloat("NUNATAK_GATE_PASS", c.Gate.Pass), "gate: pass on cosine alone at or above this")
	fs.Float64Var(&c.Gate.Pass, "min-score", envFloat("NUNATAK_GATE_PASS", c.Gate.Pass), "alias for --gate-pass")
	fs.Float64Var(&c.Gate.Floor, "gate-floor", c.Gate.Floor, "gate: refuse when cosine is below this")
	fs.Float64Var(&c.Gate.MinBM25, "gate-bm25", c.Gate.MinBM25, "gate: between floor and pass, require list agreement and BM25 per query term >= this")
	fs.BoolVar(&c.Expand, "expand", true, "rewrite borderline questions with the LLM and retrieve again")
	fs.Float64Var(&c.ExpandBand, "expand-band", answer.DefaultExpandBand, "borderline band below --gate-pass for query expansion")
	fs.StringVar(&c.Synonyms, "synonyms", filepath.Join("data", "synonyms.json"), "BM25 synonyms file")
	fs.StringVar(&c.Library, "library", "library", "folder of PDFs (and manifest.json)")
	fs.IntVar(&c.TopK, "top-k", answer.DefaultTopK, "passages sent to the model")
	hnswFlags(fs)
	return c
}

// parse accepts flags before or after positional arguments.
func parse(fs *flag.FlagSet, args []string) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, err
		}
		args = fs.Args()
		if len(args) == 0 {
			return pos, nil
		}
		pos = append(pos, args[0])
		args = args[1:]
	}
}

func (c *config) embedder() *embed.Client {
	e := embed.New(c.OllamaURL, c.EmbedModel)
	e.KeepAlive = c.KeepAlive
	return e
}

func (c *config) chat() *llm.Client {
	l := llm.New(c.OllamaURL, c.ChatModel)
	l.KeepAlive = c.KeepAlive
	return l
}

// loadIndex loads the index, its synonyms and its vector searcher.
func (c *config) loadIndex() (*index.Index, error) {
	idx, err := index.Load(c.IndexPath)
	if err != nil {
		return nil, err
	}
	if idx.EmbedModel != c.EmbedModel {
		return nil, fmt.Errorf("index was built with embedding model %q but --embed-model is %q: re-run ingest or change the flag", idx.EmbedModel, c.EmbedModel)
	}
	syn, err := index.LoadSynonyms(c.Synonyms)
	if err != nil {
		return nil, err
	}
	idx.Synonyms = syn
	if err := useVectorIndex(idx, c.VectorIndex, c.IndexPath); err != nil {
		return nil, err
	}
	return idx, nil
}

// engine loads the index and wires the answer engine. It returns an error
// if any of the required models is missing; other missing models only warn.
func (c *config) engine(ctx context.Context, required ...string) (*answer.Engine, *index.Index, error) {
	if w := sysmem.Warning(); w != "" {
		log.Printf("warning: %s", w)
	}
	idx, err := c.loadIndex()
	if err != nil {
		return nil, nil, err
	}
	if err := ollama.RequireModels(ctx, c.OllamaURL, required...); err != nil {
		return nil, nil, err
	}
	if err := ollama.RequireModels(ctx, c.OllamaURL, c.ChatModel, c.EmbedModel); err != nil {
		log.Printf("warning: %v", err)
	}
	safety, err := loadSafety(c.Library)
	if err != nil {
		return nil, nil, err
	}
	chat := c.chat()
	eng := &answer.Engine{
		Retriever:  index.NewHybrid(idx, c.embedder()),
		LLM:        chat,
		Gate:       c.Gate,
		TopK:       c.TopK,
		ExpandBand: c.ExpandBand,
		Safety:     safety,
	}
	if c.Expand {
		eng.Expander = answer.NewLLMExpander(chat)
	}
	return eng, idx, nil
}
