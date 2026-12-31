package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// Message is one turn of a conversation.
type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// Chat sends a conversation to the model and calls onText with each piece of
// the reply as it arrives. It returns the whole reply.
func (m Model) Chat(ctx context.Context, messages []Message, onText func(string)) (string, error) {
	resp, err := m.send(ctx, messages, true)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var reply strings.Builder
	filter := thinkFilter{emit: func(s string) {
		reply.WriteString(s)
		onText(s)
	}}
	lines := bufio.NewReader(resp.Body)
	for {
		line, err := lines.ReadBytes('\n')
		line = bytes.TrimSpace(bytes.TrimPrefix(bytes.TrimSpace(line), []byte("data:")))
		if len(line) > 0 && line[0] == '{' {
			var chunk struct {
				Message Message         `json:"message"`
				Error   json.RawMessage `json:"error"`
				Choices []struct {
					Delta Message `json:"delta"`
				} `json:"choices"`
			}
			if json.Unmarshal(line, &chunk) == nil {
				if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
					return reply.String(), errors.New(errorText(line))
				}
				filter.write(chunk.Message.Content)
				for _, c := range chunk.Choices {
					filter.write(c.Delta.Content)
				}
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return reply.String(), explain(ctx, m.Server, err)
		}
	}
	filter.close()
	if strings.TrimSpace(reply.String()) == "" {
		return "", errors.New("the model sent back an empty answer; try asking again")
	}
	return reply.String(), nil
}

func (m Model) send(ctx context.Context, messages []Message, disableThinking bool) (*http.Response, error) {
	body := map[string]any{"model": m.Name, "messages": messages, "stream": true}
	path := "/v1/chat/completions"
	if m.Server.Kind == Ollama {
		path = "/api/chat"
		body["options"] = map[string]any{"temperature": 0.2, "num_ctx": 8192}
		body["keep_alive"] = "30m"
		if disableThinking {
			body["think"] = false // answers start right away instead of after a long think
		}
	} else {
		body["temperature"] = 0.2
	}
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.Server.URL+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	authorize(req)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, explain(ctx, m.Server, err)
	}
	if resp.StatusCode == http.StatusOK {
		return resp, nil
	}
	defer resp.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	message := errorText(text)
	if disableThinking && m.Server.Kind == Ollama && strings.Contains(message, "think") {
		return m.send(ctx, messages, false)
	}
	if message == "" {
		message = resp.Status
	}
	return nil, fmt.Errorf("%s: %s", m.Server.Name, message)
}

func explain(ctx context.Context, s Server, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if strings.Contains(err.Error(), "refused") {
		return fmt.Errorf("%s is not running at %s. Start it and try again", s.Name, s.URL)
	}
	return fmt.Errorf("lost the connection to %s: %w", s.Name, err)
}

// errorText reads the message out of the error shapes servers use.
func errorText(data []byte) string {
	var plain struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(data, &plain) == nil && plain.Error != "" {
		return plain.Error
	}
	var nested struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(data, &nested) == nil && nested.Error.Message != "" {
		return nested.Error.Message
	}
	return strings.TrimSpace(string(data))
}

// thinkFilter drops <think>...</think>, which some models write into their answer.
type thinkFilter struct {
	emit     func(string)
	pending  string
	thinking bool
	started  bool
}

func (f *thinkFilter) write(s string) {
	f.pending += s
	for f.pending != "" {
		tag := "<think>"
		if f.thinking {
			tag = "</think>"
		}
		i := strings.Index(f.pending, tag)
		if i >= 0 {
			f.out(f.pending[:i])
			f.pending = f.pending[i+len(tag):]
			f.thinking = !f.thinking
			continue
		}
		// Hold back text that could be the start of the tag.
		keep := 0
		for n := min(len(tag)-1, len(f.pending)); n > 0; n-- {
			if strings.HasSuffix(f.pending, tag[:n]) {
				keep = n
				break
			}
		}
		f.out(f.pending[:len(f.pending)-keep])
		f.pending = f.pending[len(f.pending)-keep:]
		return
	}
}

func (f *thinkFilter) out(s string) {
	if f.thinking {
		return
	}
	if !f.started {
		s = strings.TrimLeft(s, " \n\r\t")
	}
	if s != "" {
		f.started = true
		f.emit(s)
	}
}

func (f *thinkFilter) close() {
	f.out(f.pending)
	f.pending = ""
}
