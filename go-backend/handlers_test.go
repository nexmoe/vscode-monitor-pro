package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func checkSuccess(t *testing.T, body []byte) {
	var resp Response
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatalf("response is not valid JSON: %v", err)
	}
	if !resp.Success {
		t.Fatal("expected Success: true")
	}
	if resp.Data == nil {
		t.Fatal("expected Data to be non-nil")
	}
}

func TestHealthHandler(t *testing.T) {
	req := httptest.NewRequest("GET", "/health", nil)
	w := httptest.NewRecorder()
	healthCheck(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json, got %s", ct)
	}

	var body struct {
		Success bool   `json:"success"`
		Data    string `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("JSON decode error: %v", err)
	}
	if !body.Success {
		t.Fatal("expected success=true")
	}
	if body.Data != "ok" {
		t.Fatalf("expected data='ok', got '%s'", body.Data)
	}
}

func TestAllHandler(t *testing.T) {
	req := httptest.NewRequest("GET", "/api/v1/all", nil)
	w := httptest.NewRecorder()
	getAll(w, req)

	resp := w.Result()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}

	body := readBody(t, resp)
	checkSuccess(t, body)

	var parsed struct {
		Success bool `json:"success"`
		Data    struct {
			CPU     json.RawMessage `json:"cpu"`
			Memory  json.RawMessage `json:"memory"`
			Disk    json.RawMessage `json:"disk"`
			Network json.RawMessage `json:"network"`
			Host    json.RawMessage `json:"host"`
		} `json:"data"`
	}
	mustUnmarshal(t, body, &parsed)
	if len(parsed.Data.CPU) == 0 {
		t.Fatal("all.cpu should not be empty")
	}
	if len(parsed.Data.Memory) == 0 {
		t.Fatal("all.memory should not be empty")
	}
	if len(parsed.Data.Host) == 0 {
		t.Fatal("all.host should not be empty")
	}
}

func readBody(t *testing.T, resp *http.Response) []byte {
	t.Helper()
	var buf strings.Builder
	const bufSize = 512
	for {
		b := make([]byte, bufSize)
		n, err := resp.Body.Read(b)
		if n > 0 {
			buf.Write(b[:n])
		}
		if err != nil {
			break
		}
	}
	resp.Body.Close()
	return []byte(buf.String())
}

func mustUnmarshal(t *testing.T, data []byte, v interface{}) {
	t.Helper()
	if err := json.Unmarshal(data, v); err != nil {
		t.Fatalf("JSON unmarshal: %v\nbody: %s", err, string(data))
	}
}
