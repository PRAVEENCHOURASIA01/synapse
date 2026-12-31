// Package ai finds AI models running on this computer and talks to them.
package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

// The two ways local AI servers can be talked to.
const (
	Ollama = "ollama"
	OpenAI = "openai"
)

// Server is a program on this computer that runs AI models.
type Server struct {
	Name string
	URL  string
	Kind string
}

// Model is one model on one server.
type Model struct {
	Server Server
	Name   string
	Size   int64
}

// knownServers are the addresses local AI apps use unless told otherwise.
func knownServers() []Server {
	return []Server{
		{"Ollama", ollamaURL(os.Getenv("OLLAMA_HOST")), Ollama},
		{"LM Studio", "http://127.0.0.1:1234", OpenAI},
		{"llama.cpp", "http://127.0.0.1:8080", OpenAI},
		{"Jan", "http://127.0.0.1:1337", OpenAI},
		{"vLLM", "http://127.0.0.1:8000", OpenAI},
	}
}

func ollamaURL(host string) string {
	const def = "http://127.0.0.1:11434"
	host = strings.TrimSpace(host)
	if host == "" {
		return def
	}
	if !strings.Contains(host, "://") {
		host = "http://" + host
	}
	u, err := url.Parse(host)
	if err != nil {
		return def
	}
	name, port := u.Hostname(), u.Port()
	if name == "" || name == "0.0.0.0" || name == "::" {
		name = "127.0.0.1"
	}
	if port == "" {
		port = "11434"
	}
	return u.Scheme + "://" + net.JoinHostPort(name, port)
}

// Discover asks every known server on this computer for its models.
func Discover(ctx context.Context) []Model {
	servers := knownServers()
	found := make([][]Model, len(servers))
	var wg sync.WaitGroup
	for i, s := range servers {
		wg.Add(1)
		go func(i int, s Server) {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
			defer cancel()
			found[i], _ = s.Models(ctx)
		}(i, s)
	}
	wg.Wait()
	var all []Model
	for _, f := range found {
		all = append(all, f...)
	}
	return all
}

// Connect works out what kind of server is at an address and lists its models.
func Connect(ctx context.Context, address string) ([]Model, error) {
	address = CleanURL(address)
	var firstErr error
	for _, kind := range []string{Ollama, OpenAI} {
		name := hostOf(address)
		if kind == Ollama {
			name = "Ollama"
		}
		models, err := Server{Name: name, URL: address, Kind: kind}.Models(ctx)
		if err == nil && len(models) > 0 {
			return models, nil
		}
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if firstErr == nil {
		firstErr = fmt.Errorf("%s answered but has no models", address)
	}
	return nil, firstErr
}

// CleanURL turns what a person types into the base address of a server.
func CleanURL(address string) string {
	address = strings.TrimRight(strings.TrimSpace(address), "/")
	if !strings.Contains(address, "://") {
		address = "http://" + address
	}
	return strings.TrimSuffix(address, "/v1")
}

func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil && u.Host != "" {
		return u.Host
	}
	return address
}

// IsLocal reports whether an address is on this computer or its own network.
func IsLocal(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast())
}

// Models lists the chat models a server has.
func (s Server) Models(ctx context.Context) ([]Model, error) {
	path := "/v1/models"
	if s.Kind == Ollama {
		path = "/api/tags"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.URL+path, nil)
	if err != nil {
		return nil, err
	}
	authorize(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("nothing is answering at %s", s.URL)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", s.URL, resp.Status)
	}
	var body struct {
		Models []struct {
			Name         string   `json:"name"`
			Size         int64    `json:"size"`
			RemoteHost   string   `json:"remote_host"`
			Capabilities []string `json:"capabilities"`
		} `json:"models"`
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&body); err != nil {
		return nil, fmt.Errorf("%s is not an AI server Synapse understands", s.URL)
	}
	var models []Model
	if s.Kind == Ollama {
		for _, m := range body.Models {
			// Ollama also lists models that run in its cloud. Those are not offline.
			if m.RemoteHost != "" || isEmbedding(m.Name) || !canChat(m.Capabilities) {
				continue
			}
			models = append(models, Model{Server: s, Name: m.Name, Size: m.Size})
		}
		return models, nil
	}
	for _, m := range body.Data {
		if !isEmbedding(m.ID) {
			models = append(models, Model{Server: s, Name: m.ID})
		}
	}
	return models, nil
}

func canChat(capabilities []string) bool {
	if len(capabilities) == 0 {
		return true // older Ollama versions do not say
	}
	for _, c := range capabilities {
		if c == "completion" {
			return true
		}
	}
	return false
}

func isEmbedding(name string) bool {
	name = strings.ToLower(name)
	return strings.Contains(name, "embed") || strings.Contains(name, "rerank")
}

func authorize(req *http.Request) {
	if key := os.Getenv("SYNAPSE_API_KEY"); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
}
