package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/pritam-ago/nunatak/internal/server"
)

func runServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ExitOnError)
	c := commonFlags(fs)
	port := fs.Int("port", 8080, "HTTP port")
	host := fs.String("host", "127.0.0.1", "interface to listen on (0.0.0.0 to share on the local network)")
	station := fs.String("station", env("NUNATAK_STATION", ""), "base station URL for library sync, e.g. http://192.168.1.10:9000")
	if _, err := parse(fs, args); err != nil {
		return err
	}
	eng, idx, err := c.engine(ctx)
	if err != nil {
		return err
	}
	srv := server.New(eng, server.Config{
		OllamaURL:  c.OllamaURL,
		ChatModel:  c.ChatModel,
		EmbedModel: c.EmbedModel,
		Stats:      func() (int, []string) { return idx.Len(), idx.Docs() },
		Gate:       c.Gate,
	})
	srv.Sync = &syncer{cfg: c, idx: idx, station: strings.TrimRight(*station, "/"), safety: eng.Safety}
	srv.WatchOllama(ctx, 5*time.Second)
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
	log.Printf("Nunatak serving %d chunks from %v (%s vector index)", idx.Len(), idx.Docs(), idx.VectorSearcher().Name())
	log.Printf("Open http://%s  (chat %s, embed %s, gate floor %.2f / pass %.2f / bm25 %.2f)",
		addr, c.ChatModel, c.EmbedModel, c.Gate.Floor, c.Gate.Pass, c.Gate.MinBM25)
	if err := hs.Serve(ln); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
