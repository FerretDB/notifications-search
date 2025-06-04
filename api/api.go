package api

import (
	"context"
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"net"
	"net/http"

	"github.com/FerretDB/notifications-search/models"
	"github.com/FerretDB/notifications-search/ollama"
)

//go:embed *.js
//go:embed *.html
var files embed.FS

var resultT = template.Must(template.New("").Parse(`
<div class='result-item'>
	<p>{{.Title}}</p>
	<p>
		<span>{{.Repo}}</span>
		<span>{{.Reason}}</span>
		<span>{{.Type}}</span>
		<span>{{.CosmosMeta.Score}}</span>
	</p>
</div>
`))

type Server struct {
	addr string
	db   *models.DB
	ol   *ollama.Client
	l    *slog.Logger
}

func NewServer(addr string, db *models.DB, ol *ollama.Client, l *slog.Logger) *Server {
	return &Server{
		addr: addr,
		db:   db,
		ol:   ol,
		l:    l,
	}
}

// searchHandler handles search requests.
func (s *Server) searchHandler(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("query")
	if query == "" {
		http.Error(w, "Query parameter is required", http.StatusBadRequest)
		return
	}

	vector, err := s.ol.Embed(query)
	if err != nil {
		http.Error(w, "Failed to generate vector", http.StatusInternalServerError)
		s.l.ErrorContext(r.Context(), "Failed to generate vector", slog.String("error", err.Error()))
		return
	}

	ns, err := s.db.VectorSearch(r.Context(), vector[0])
	if err != nil {
		http.Error(w, "Failed to perform vector search", http.StatusInternalServerError)
		s.l.ErrorContext(r.Context(), "Failed to perform vector search", slog.String("error", err.Error()))
		return
	}

	w.Header().Set("Content-Type", "text/html")
	for _, n := range ns {
		if err = resultT.Execute(w, n); err != nil {
			s.l.ErrorContext(r.Context(), "Failed to render result", slog.String("error", err.Error()))
			return
		}
	}
}

// Run runs the server until context is done.
func (s *Server) Run(ctx context.Context) {
	s.l.Info(fmt.Sprintf("Starting server on http://%s/", s.addr))

	mux := http.NewServeMux()

	mux.HandleFunc("/api/search", s.searchHandler)

	mux.Handle("/", http.FileServerFS(files))

	ctx, cancel := context.WithCancel(ctx)

	server := http.Server{
		Addr:    s.addr,
		Handler: mux,
		BaseContext: func(net.Listener) context.Context {
			return ctx
		},
	}

	go func() {
		if err := server.ListenAndServe(); err != nil {
			s.l.WarnContext(ctx, "Serve error", slog.String("error", err.Error()))
		}
		cancel()
	}()

	<-ctx.Done()

	if err := server.Close(); err != nil {
		s.l.ErrorContext(ctx, "Close error", slog.String("error", err.Error()))
	}
}
