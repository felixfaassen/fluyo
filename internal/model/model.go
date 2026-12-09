// Package model is Fluyo's one interface to a language model: a system prompt, messages and a JSON
// schema in, structured output as JSON and token counts out. Two wire formats cover the providers:
// openai, the OpenAI-compatible chat API that Ollama, vLLM, LM Studio and many hosts offer, and
// anthropic, the Anthropic Messages API.
package model

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/crypto/x509roots/fallback/bundle"
)

// Config is the instance's model. Key may be empty for a local model that takes none.
type Config struct {
	Provider string // openai or anthropic
	Endpoint string // base URL: https://api.openai.com/v1, http://ollama:11434/v1, https://api.anthropic.com
	Name     string // the model name the provider knows
	Key      string // never logged
}

// Message is one turn of the conversation: role user or assistant.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Request asks for output that fits Schema. Feature names what asked, for the audit log.
type Request struct {
	Feature, System string
	Messages                 []Message
	Schema                   json.RawMessage
	MaxTokens                int
}

// Result is the model's output, valid JSON, with the tokens it took.
type Result struct {
	JSON                      json.RawMessage
	InputTokens, OutputTokens int
}

// Client sends one request and returns its structured output.
type Client interface {
	Structured(ctx context.Context, r Request) (Result, error)
}

const (
	callTimeout = 2 * time.Minute
	maxResponse = 1 << 20
	toolName    = "output"
)

// New returns the client for c's provider.
func New(c Config) (Client, error) {
	if c.Name == "" || c.Endpoint == "" {
		return nil, errors.New("model: a provider needs an endpoint and a model name")
	}
	h := &httpClient{c: c, http: &http.Client{Timeout: callTimeout, Transport: &http.Transport{
		Proxy: http.ProxyFromEnvironment, TLSClientConfig: &tls.Config{RootCAs: roots()},
	}}}
	switch c.Provider {
	case "openai":
		return openAI{h}, nil
	case "anthropic":
		return anthropic{h}, nil
	}
	return nil, fmt.Errorf("model: unknown provider %q: openai or anthropic", c.Provider)
}

// roots trusts the system's roots (in the image, SSL_CERT_FILE: the cluster's CA, for a model in
// the cluster) and the web's roots built into Fluyo, for a model host on the internet.
func roots() *x509.CertPool {
	p, err := x509.SystemCertPool()
	if err != nil {
		p = x509.NewCertPool()
	}
	for r := range bundle.Roots() {
		c, err := x509.ParseCertificate(r.Certificate)
		if err != nil {
			continue
		}
		if r.Constraint == nil {
			p.AddCert(c)
		} else {
			p.AddCertWithConstraint(c, r.Constraint)
		}
	}
	return p
}

type httpClient struct {
	c    Config
	http *http.Client
}

// post sends body to path and decodes the answer into out. Errors name the provider and the HTTP
// status, never the key or the answer's body.
func (h *httpClient) post(ctx context.Context, path string, header http.Header, body, out any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(h.c.Endpoint, "/")+path, bytes.NewReader(b))
	if err != nil {
		return fmt.Errorf("model %s: bad endpoint", h.c.Provider)
	}
	req.Header = header
	req.Header.Set("Content-Type", "application/json")
	resp, err := h.http.Do(req)
	if err != nil {
		return fmt.Errorf("model %s: %w", h.c.Provider, errors.Unwrap(err)) // the url.Error's URL is left out
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	switch {
	case err != nil:
		return fmt.Errorf("model %s: reading the answer: %w", h.c.Provider, err)
	case resp.StatusCode/100 != 2:
		return fmt.Errorf("model %s: HTTP %d", h.c.Provider, resp.StatusCode)
	case len(raw) > maxResponse:
		return fmt.Errorf("model %s: the answer is larger than %d bytes", h.c.Provider, maxResponse)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("model %s: the answer is not JSON", h.c.Provider)
	}
	return nil
}

func valid(provider string, j []byte, in, out int) (Result, error) {
	if !json.Valid(j) {
		return Result{}, fmt.Errorf("model %s: the output is not JSON", provider)
	}
	return Result{JSON: j, InputTokens: in, OutputTokens: out}, nil
}

type openAI struct{ *httpClient }

// Structured posts to {endpoint}/chat/completions with a json_schema response format.
func (o openAI) Structured(ctx context.Context, r Request) (Result, error) {
	msgs := append([]Message{{Role: "system", Content: r.System}}, r.Messages...)
	body := map[string]any{
		"model": o.c.Name, "messages": msgs, "max_tokens": r.MaxTokens,
		"response_format": map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": toolName, "strict": true, "schema": r.Schema,
		}},
	}
	h := http.Header{}
	if o.c.Key != "" {
		h.Set("Authorization", "Bearer "+o.c.Key)
	}
	var out struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Prompt     int `json:"prompt_tokens"`
			Completion int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := o.post(ctx, "/chat/completions", h, body, &out); err != nil {
		return Result{}, err
	}
	if len(out.Choices) == 0 {
		return Result{}, errors.New("model openai: the answer has no choice")
	}
	return valid("openai", []byte(out.Choices[0].Message.Content), out.Usage.Prompt, out.Usage.Completion)
}

type anthropic struct{ *httpClient }

// Structured posts to {endpoint}/v1/messages with one tool, forced, whose input is the schema.
func (a anthropic) Structured(ctx context.Context, r Request) (Result, error) {
	body := map[string]any{
		"model": a.c.Name, "max_tokens": r.MaxTokens, "system": r.System, "messages": r.Messages,
		"tools":       []any{map[string]any{"name": toolName, "description": "Give the answer.", "input_schema": r.Schema}},
		"tool_choice": map[string]any{"type": "tool", "name": toolName},
	}
	h := http.Header{}
	h.Set("anthropic-version", "2023-06-01")
	if a.c.Key != "" {
		h.Set("x-api-key", a.c.Key)
	}
	var out struct {
		Content []struct {
			Type  string          `json:"type"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
	}
	if err := a.post(ctx, "/v1/messages", h, body, &out); err != nil {
		return Result{}, err
	}
	for _, c := range out.Content {
		if c.Type == "tool_use" {
			return valid("anthropic", c.Input, out.Usage.Input, out.Usage.Output)
		}
	}
	return Result{}, errors.New("model anthropic: the answer has no tool use")
}
