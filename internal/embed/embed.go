// Package embed is a client for Ollama's /api/embed endpoint.
package embed

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/ollama"
)

// Timeout bounds every embedding request.
const Timeout = 60 * time.Second

// Client embeds text with one Ollama model.
type Client struct {
	BaseURL string
	Model   string
	// Task prefixes. nomic-embed-text is trained with "search_document: "
	// and "search_query: " prefixes; other models leave them empty.
	DocPrefix   string
	QueryPrefix string
	// KeepAlive is how long Ollama keeps the model loaded ("30m"); empty uses the server default.
	KeepAlive string
}

// New returns a client, setting task prefixes for models known to use them.
func New(baseURL, model string) *Client {
	c := &Client{BaseURL: baseURL, Model: model}
	if strings.Contains(model, "nomic-embed") {
		c.DocPrefix = "search_document: "
		c.QueryPrefix = "search_query: "
	}
	return c
}

// EmbedDocuments embeds passages for the index. Vectors are L2-normalised.
func (c *Client) EmbedDocuments(ctx context.Context, texts []string) ([][]float32, error) {
	in := make([]string, len(texts))
	for i, t := range texts {
		in[i] = c.DocPrefix + t
	}
	return c.embed(ctx, in)
}

// EmbedQuery embeds one search query. The vector is L2-normalised.
func (c *Client) EmbedQuery(ctx context.Context, q string) ([]float32, error) {
	v, err := c.embed(ctx, []string{c.QueryPrefix + q})
	if err != nil {
		return nil, err
	}
	return v[0], nil
}

func (c *Client) embed(ctx context.Context, input []string) ([][]float32, error) {
	req := map[string]any{"model": c.Model, "input": input}
	if c.KeepAlive != "" {
		req["keep_alive"] = c.KeepAlive
	}
	var resp struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := ollama.PostJSON(ctx, c.BaseURL, "/api/embed", c.Model, Timeout, req, &resp); err != nil {
		return nil, err
	}
	if len(resp.Embeddings) != len(input) {
		return nil, fmt.Errorf("ollama /api/embed returned %d vectors for %d inputs", len(resp.Embeddings), len(input))
	}
	for _, v := range resp.Embeddings {
		Normalize(v)
	}
	return resp.Embeddings, nil
}

// Normalize scales v to unit length in place, so cosine similarity is a dot product.
func Normalize(v []float32) {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	if s == 0 {
		return
	}
	n := float32(1 / math.Sqrt(s))
	for i := range v {
		v[i] *= n
	}
}

// EmbedQueries embeds several search queries in one request.
func (c *Client) EmbedQueries(ctx context.Context, qs []string) ([][]float32, error) {
	in := make([]string, len(qs))
	for i, q := range qs {
		in[i] = c.QueryPrefix + q
	}
	return c.embed(ctx, in)
}
