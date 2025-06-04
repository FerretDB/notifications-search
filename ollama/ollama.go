// Package ollama provides a client for the Ollama API.
package ollama

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/FerretDB/gh"
)

// https://ollama.com/search?c=embedding
const modelName = "snowflake-arctic-embed2:latest"

// Client represents an Ollama API client.
type Client struct {
	baseURL *url.URL
	l       *slog.Logger
	c       *http.Client
}

// NewClient creates a new Ollama API client.
func NewClient(baseURL string, l *slog.Logger) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}

	c := &Client{
		baseURL: u,
		l:       l,
		c: &http.Client{
			Transport: gh.NewTransport(http.DefaultTransport, gh.SLogPrintf(l)),
		},
	}

	l.Info("Loading model...")
	if _, err = c.Embed(""); err != nil {
		return nil, err
	}

	return c, nil
}

// Embed generates vector embeddings for the given texts using the Ollama API.
func (c *Client) Embed(texts ...string) ([][]float64, error) {
	type request struct {
		Model    string   `json:"model"`
		Input    []string `json:"input"`
		Truncate bool     `json:"truncate"`
	}

	req, err := json.Marshal(request{
		Model:    modelName,
		Input:    texts,
		Truncate: false,
	})
	if err != nil {
		return nil, err
	}

	resp, err := c.c.Post(c.baseURL.JoinPath("/api/embed").String(), "application/json", bytes.NewReader(req))
	if err != nil {
		return nil, err
	}

	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("unexpected status code: %d", resp.StatusCode)
	}

	defer resp.Body.Close()

	var response struct {
		Embeddings [][]float64 `json:"embeddings"`
	}
	if err = json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, err
	}

	if len(texts) != len(response.Embeddings) {
		return nil, fmt.Errorf("expected %d embeddings, got %d", len(texts), len(response.Embeddings))
	}

	return response.Embeddings, nil
}
