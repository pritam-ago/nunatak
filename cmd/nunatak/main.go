// Command nunatak is an offline question-answering assistant for polar field
// teams. It answers from a local PDF library through a local Ollama model
// and cites document and page for every answer.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/answer"
	"github.com/pritam-ago/nunatak/internal/embed"
	"github.com/pritam-ago/nunatak/internal/eval"
	"github.com/pritam-ago/nunatak/internal/index"
	"github.com/pritam-ago/nunatak/internal/ingest"
	"github.com/pritam-ago/nunatak/internal/llm"
	"github.com/pritam-ago/nunatak/internal/ollama"
	"github.com/pritam-ago/nunatak/internal/server"
)

const usage = `Nunatak: offline answers from a polar field library.

Usage:
  nunatak ingest [--library ./library] [--index ./data/index.json]
  nunatak serve  [--port 8080] [--host 127.0.0.1]
  nunatak ask    "question" [--json]
  nunatak eval   [--file eval/questions.json] [--out eval/results.md]

Common flags (also set by environment variables):
  --ollama URL        Ollama server      (NUNATAK_OLLAMA_URL, default http://localhost:11434)
  --chat-model NAME   answer model       (NUNATAK_CHAT_MODEL, default qwen3:8b)
  --embed-model NAME  embedding model    (NUNATAK_EMBED_MODEL, default nomic-embed-text)
  --index PATH        index file         (NUNATAK_INDEX, default data/index.json)
  --min-score X       evidence gate      (NUNATAK_MIN_SCORE, default 0.55)
  --top-k N           passages sent to the model (default 5)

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

	cmd, args := os.Args[1], os.Args[2:]
	var err error
	switch cmd {
	case "ingest":
		err = runIngest(ctx, args)
	case "serve":
		err = runServe(ctx, args)
	case "ask":
		err = runAsk(ctx, args)
	case "eval":
		err = runEval(ctx, args)
	case "help", "-h", "--help":
		fmt.Print(usage)
		return
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", cmd, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// config holds the flags shared by every command.
type config struct {
	OllamaURL  string
	ChatModel  string
	EmbedModel string
	IndexPath  string
	MinScore   float64
	TopK       int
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
	c := &config{}
	fs.StringVar(&c.OllamaURL, "ollama", env("NUNATAK_OLLAMA_URL", ollama.DefaultURL), "Ollama server URL")
	fs.StringVar(&c.ChatModel, "chat-model", env("NUNATAK_CHAT_MODEL", "qwen3:8b"), "Ollama model for answers")
	fs.StringVar(&c.EmbedModel, "embed-model", env("NUNATAK_EMBED_MODEL", "nomic-embed-text"), "Ollama model for embeddings")
	fs.StringVar(&c.IndexPath, "index", env("NUNATAK_INDEX", filepath.Join("data", "index.json")), "index file")
	fs.Float64Var(&c.MinScore, "min-score", envFloat("NUNATAK_MIN_SCORE", answer.DefaultMinScore), "evidence gate: refuse when the best cosine similarity is below this")
	fs.IntVar(&c.TopK, "top-k", answer.DefaultTopK, "passages sent to the model")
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

// --- ingest ---

func runIngest(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ingest", flag.ExitOnError)
	c := commonFlags(fs)
	lib := fs.String("library", "library", "folder of PDFs")
	size := fs.Int("chunk-size", ingest.DefaultChunkSize, "chunk size in characters")
	overlap := fs.Int("overlap", ingest.DefaultChunkOverlap, "chunk overlap in characters")
	batch := fs.Int("batch", 32, "chunks per embedding request")
	if _, err := parse(fs, args); err != nil {
		return err
	}

	files, err := ingest.ListPDFs(*lib)
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("no PDFs in %s: add some, or run scripts/fetch-library.ps1 (Windows) or scripts/fetch-library.sh", *lib)
	}
	if err := ollama.RequireModels(ctx, c.OllamaURL, c.EmbedModel); err != nil {
		return err
	}

	var chunks []index.Chunk
	for _, f := range files {
		pages, err := ingest.ExtractPages(f)
		if err != nil {
			log.Printf("ingest: skipping %s: %v", filepath.Base(f), err)
			continue
		}
		doc := ingest.DocName(f)
		cs := ingest.ChunkPages(doc, pages, *size, *overlap)
		log.Printf("ingest: %s: %d pages with text, %d chunks", doc, len(pages), len(cs))
		chunks = append(chunks, cs...)
	}
	if len(chunks) == 0 {
		return errors.New("no text extracted from any PDF (are they scanned images?)")
	}

	emb := embed.New(c.OllamaURL, c.EmbedModel)
	vectors := make([][]float32, 0, len(chunks))
	start := time.Now()
	for i := 0; i < len(chunks); i += *batch {
		end := min(i+*batch, len(chunks))
		texts := make([]string, end-i)
		for j := range texts {
			texts[j] = chunks[i+j].Text
		}
		vs, err := emb.EmbedDocuments(ctx, texts)
		if err != nil {
			return fmt.Errorf("embed chunks %d-%d: %w", i+1, end, err)
		}
		vectors = append(vectors, vs...)
		log.Printf("ingest: embedded %d/%d chunks", end, len(chunks))
	}

	idx, err := index.New(c.EmbedModel, chunks, vectors)
	if err != nil {
		return err
	}
	if err := idx.Save(c.IndexPath); err != nil {
		return fmt.Errorf("save index: %w", err)
	}
	fmt.Printf("Indexed %d chunks from %d documents (%d-dim vectors) in %s → %s\n",
		len(chunks), len(idx.Docs()), idx.Dim, time.Since(start).Round(time.Second), c.IndexPath)
	return nil
}

// --- shared loading for serve / ask / eval ---

// loadEngine loads the index and wires the engine. It returns an error if
// any of the required models is missing; other missing models only warn.
func loadEngine(ctx context.Context, c *config, required ...string) (*answer.Engine, *index.Index, error) {
	idx, err := index.Load(c.IndexPath)
	if err != nil {
		return nil, nil, err
	}
	if idx.EmbedModel != c.EmbedModel {
		return nil, nil, fmt.Errorf("index was built with embedding model %q but --embed-model is %q: re-run ingest or change the flag", idx.EmbedModel, c.EmbedModel)
	}
	if err := ollama.RequireModels(ctx, c.OllamaURL, required...); err != nil {
		return nil, nil, err
	}
	if err := ollama.RequireModels(ctx, c.OllamaURL, c.ChatModel, c.EmbedModel); err != nil {
		log.Printf("warning: %v", err)
	}
	eng := &answer.Engine{
		Retriever: index.NewHybrid(idx, embed.New(c.OllamaURL, c.EmbedModel)),
		LLM:       llm.New(c.OllamaURL, c.ChatModel),
		MinScore:  c.MinScore,
		TopK:      c.TopK,
	}
	return eng, idx, nil
}

// --- serve ---

func runServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	c := commonFlags(fs)
	port := fs.Int("port", 8080, "HTTP port")
	host := fs.String("host", "127.0.0.1", "interface to listen on (0.0.0.0 to share on the local network)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	eng, idx, err := loadEngine(ctx, c)
	if err != nil {
		return err
	}
	srv := server.New(eng, server.Config{
		OllamaURL:  c.OllamaURL,
		ChatModel:  c.ChatModel,
		EmbedModel: c.EmbedModel,
		Chunks:     len(idx.Chunks),
		Documents:  idx.Docs(),
		MinScore:   c.MinScore,
	})
	addr := net.JoinHostPort(*host, strconv.Itoa(*port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("cannot listen on %s (is another program using port %d? try --port %d): %w", addr, *port, *port+1, err)
	}
	hs := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = hs.Shutdown(shutdown)
	}()
	log.Printf("Nunatak serving %d chunks from %v", len(idx.Chunks), idx.Docs())
	log.Printf("Open http://%s  (chat %s, embed %s, min-score %.2f)", addr, c.ChatModel, c.EmbedModel, c.MinScore)
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// --- ask ---

func runAsk(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ask", flag.ExitOnError)
	c := commonFlags(fs)
	asJSON := fs.Bool("json", false, "print the full JSON response")
	retrieveOnly := fs.Bool("retrieve-only", false, "print the ranked passages and scores without calling the LLM (for tuning --min-score)")
	pos, err := parse(fs, args)
	if err != nil {
		return err
	}
	q := strings.TrimSpace(strings.Join(pos, " "))
	if q == "" {
		return errors.New(`usage: nunatak ask "your question"`)
	}
	if *retrieveOnly {
		eng, _, err := loadEngine(ctx, c, c.EmbedModel)
		if err != nil {
			return err
		}
		ret, err := eng.Retriever.Retrieve(ctx, q, eng.TopK)
		if err != nil {
			return err
		}
		gate := "pass"
		if ret.TopCosine < c.MinScore {
			gate = "REFUSE"
		}
		fmt.Printf("top cosine %.4f (min-score %.2f → gate %s)\n", ret.TopCosine, c.MinScore, gate)
		for i, r := range ret.Results {
			fmt.Printf("[S%d] %s p.%d  cos=%.3f vec#%d bm25=%.2f bm25#%d rrf=%.4f\n     %s\n", i+1, r.Chunk.Doc, r.Chunk.Page,
				r.Cosine, r.VecRank, r.BM25, r.BM25Rank, r.RRF, preview(r.Chunk.Text, 160))
		}
		return nil
	}
	eng, _, err := loadEngine(ctx, c, c.ChatModel, c.EmbedModel)
	if err != nil {
		return err
	}
	resp, err := eng.Ask(ctx, q)
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(resp)
	}
	if resp.SafetyPassage != nil {
		p := resp.SafetyPassage
		fmt.Printf("!! EMERGENCY STEPS FROM THE MANUAL (%s, p.%d):\n%s\n\n", p.Doc, p.Page, p.Text)
	}
	fmt.Println(resp.Answer)
	for _, ci := range resp.Citations {
		fmt.Printf("  [%s] %s, p.%d\n", ci.Tag, ci.Doc, ci.Page)
	}
	reason := ""
	if resp.Refused {
		reason = ", refused: " + resp.RefusalReason
	}
	fmt.Printf("(%d ms, top score %.3f%s)\n", resp.LatencyMS, resp.TopScore, reason)
	return nil
}

// --- eval ---

func runEval(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("eval", flag.ExitOnError)
	c := commonFlags(fs)
	file := fs.String("file", filepath.Join("eval", "questions.json"), "questions file")
	out := fs.String("out", filepath.Join("eval", "results.md"), "markdown report to write (empty to skip)")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	qs, err := eval.Load(*file)
	if err != nil {
		return err
	}
	eng, _, err := loadEngine(ctx, c, c.ChatModel, c.EmbedModel)
	if err != nil {
		return err
	}
	log.Printf("eval: %d questions", len(qs))
	rep := eval.Run(ctx, eng, qs, func(i int, o eval.Outcome) {
		status := "ok"
		if !o.Correct {
			status = "MISS"
		}
		log.Printf("eval %d/%d %s: %s → %s", i+1, len(qs), status, o.Q, o.Detail)
	})
	fmt.Println()
	fmt.Print(rep.Table())
	if *out != "" {
		meta := fmt.Sprintf("Chat model: `%s` · Embedding model: `%s` · min-score: %.2f · top-k: %d",
			c.ChatModel, c.EmbedModel, c.MinScore, c.TopK)
		if err := os.WriteFile(*out, []byte(rep.Markdown(meta)), 0o644); err != nil {
			return err
		}
		fmt.Println("Wrote", *out)
	}
	return nil
}

func preview(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
