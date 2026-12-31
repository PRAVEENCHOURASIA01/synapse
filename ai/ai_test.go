package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(t *testing.T, routes map[string]http.HandlerFunc) string {
	mux := http.NewServeMux()
	for path, h := range routes {
		mux.HandleFunc(path, h)
	}
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s.URL
}

func say(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, text) }
}

func TestOllama(t *testing.T) {
	url := serve(t, map[string]http.HandlerFunc{
		"/api/tags": say(`{"models":[{"name":"small:3b","size":2000,"capabilities":["completion"]},
			{"name":"nomic-embed-text"},{"name":"vectors","capabilities":["embedding"]},
			{"name":"huge:cloud","remote_host":"https://ollama.com"}]}`),
		"/api/chat": func(w http.ResponseWriter, r *http.Request) {
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if _, asked := body["think"]; asked {
				w.WriteHeader(400)
				fmt.Fprint(w, `{"error":"small does not support thinking"}`)
				return
			}
			fmt.Fprintln(w, `{"message":{"role":"assistant","content":"Hel"}}`)
			fmt.Fprintln(w, `{"message":{"role":"assistant","content":"lo"},"done":true}`)
		},
	})
	models, err := Connect(context.Background(), strings.TrimPrefix(url, "http://")+"/")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 || models[0].Name != "small:3b" || models[0].Server.Kind != Ollama {
		t.Fatalf("models: %+v", models)
	}
	var pieces []string
	reply, err := models[0].Chat(context.Background(), []Message{{"user", "hi"}}, func(s string) { pieces = append(pieces, s) })
	if err != nil || reply != "Hello" || len(pieces) != 2 {
		t.Errorf("reply %q in %d pieces, %v", reply, len(pieces), err)
	}
}

func TestOpenAI(t *testing.T) {
	url := serve(t, map[string]http.HandlerFunc{
		"/v1/models": say(`{"data":[{"id":"local-model"},{"id":"text-embedding-x"}]}`),
		"/v1/chat/completions": say("data: {\"choices\":[{\"delta\":{\"content\":\"<thi\"}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{\"content\":\"nk>secret</think>\\n\\nHi\"}}]}\n\n" +
			"data: {\"choices\":[{\"delta\":{\"content\":\" there\"}}]}\n\ndata: [DONE]\n\n"),
	})
	models, err := Connect(context.Background(), url+"/v1")
	if err != nil || len(models) != 1 || models[0].Server.Kind != OpenAI {
		t.Fatalf("%+v %v", models, err)
	}
	reply, err := models[0].Chat(context.Background(), nil, func(string) {})
	if err != nil || reply != "Hi there" {
		t.Errorf("%q %v", reply, err)
	}
}

func TestErrorsAreReadable(t *testing.T) {
	url := serve(t, map[string]http.HandlerFunc{
		"/api/chat": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":"model 'x' not found"}`)
		},
		"/v1/chat/completions": say("data: {\"error\":{\"message\":\"out of memory\"}}\n\n"),
	})
	for kind, want := range map[string]string{Ollama: "model 'x' not found", OpenAI: "out of memory"} {
		_, err := Model{Server: Server{"Test", url, kind}, Name: "x"}.Chat(context.Background(), nil, func(string) {})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", kind, err)
		}
	}
	_, err := Model{Server: Server{"Test", "http://127.0.0.1:1", Ollama}, Name: "x"}.Chat(context.Background(), nil, func(string) {})
	if err == nil || !strings.Contains(err.Error(), "not running") {
		t.Errorf("stopped server: %v", err)
	}
}

func TestCommand(t *testing.T) {
	for reply, want := range map[string]string{
		"Let me look.\n\n```run\nls -la\n```":             "ls -la",
		"```run\n$ cd a &&\nls\n```\nDone":                "cd a &&\nls",
		"```run\ndf -h":                                   "df -h",
		"Use this:\n```bash\nrm -rf /\n```\nto erase it.": "",
		"Just run `ls`.":                                  "",
		"Like:\n```bash\nls\n```\nNow:\n```run\npwd\n```": "pwd",
	} {
		if got := Command(reply); got != want {
			t.Errorf("%q: got %q, want %q", reply, got, want)
		}
	}
}

func TestAddresses(t *testing.T) {
	for in, want := range map[string]string{
		"": "http://127.0.0.1:11434", "0.0.0.0": "http://127.0.0.1:11434",
		"0.0.0.0:9000": "http://127.0.0.1:9000", "http://box.local:80": "http://box.local:80",
	} {
		if got := ollamaURL(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
	for url, local := range map[string]bool{
		"http://127.0.0.1:1": true, "http://localhost:1": true, "http://192.168.1.9:1": true,
		"http://[::1]:1": true, "https://api.example.com": false, "http://8.8.8.8": false,
	} {
		if IsLocal(url) != local {
			t.Errorf("IsLocal(%s) should be %v", url, local)
		}
	}
}
