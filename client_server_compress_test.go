package crocgodyl

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"
)

type compressionTestTransport func(*http.Request) (*http.Response, error)

func (rt compressionTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return rt(r)
}

func TestCompressServerFilesWithResult(t *testing.T) {
	const result = `{"object":"file_object","attributes":{"name":"archive 雪.tar.gz","size":42,"is_file":true,"is_symlink":false}}`
	const responseLimit = 64 << 10
	selection := CompressDescriptor{Root: "./nested /", Files: []string{" second ", "a%2Fb", "雪"}}

	for _, tt := range []struct {
		name     string
		status   int
		location string
		body     string
		gzip     bool
		wantFile bool
	}{
		{name: "file", body: result, wantFile: true},
		{name: "exact decoded limit", body: result + strings.Repeat(" ", responseLimit-len(result)), gzip: true, wantFile: true},
		{name: "over decoded limit", body: result + strings.Repeat(" ", responseLimit-len(result)+1), gzip: true},
		{name: "over plain limit", body: result + strings.Repeat(" ", responseLimit-len(result)+1)},
		{name: "not yet confirmed", status: http.StatusAccepted, body: result},
		{name: "no content", status: http.StatusNoContent},
		{name: "forbidden", status: http.StatusForbidden},
		{name: "conflict", status: http.StatusConflict},
		{name: "bad selection", status: http.StatusUnprocessableEntity},
		{name: "panel timeout", status: http.StatusGatewayTimeout},
		{name: "redirect with method change", status: http.StatusSeeOther, location: "/next"},
		{name: "redirect preserving method", status: http.StatusTemporaryRedirect, location: "/next"},
		{name: "malformed redirect", status: http.StatusFound, location: ":%"},
		{name: "malformed JSON", body: `{`},
		{name: "invalid UTF-8", body: strings.Replace(result, "雪", "\xff", 1)},
		{name: "wrong object", body: strings.Replace(result, `"file_object"`, `"list"`, 1)},
		{name: "null attributes", body: `{"object":"file_object","attributes":null}`},
		{name: "missing is_file", body: strings.Replace(result, `"is_file":true,`, "", 1)},
		{name: "missing is_symlink", body: strings.Replace(result, `,"is_symlink":false`, "", 1)},
		{name: "null is_symlink", body: strings.Replace(result, `"is_symlink":false`, `"is_symlink":null`, 1)},
		{name: "directory", body: strings.Replace(result, `"is_file":true`, `"is_file":false`, 1)},
		{name: "symlink", body: strings.Replace(result, `"is_symlink":false`, `"is_symlink":true`, 1)},
		{name: "empty basename", body: strings.Replace(result, "archive 雪.tar.gz", "", 1)},
		{name: "dot", body: strings.Replace(result, "archive 雪.tar.gz", ".", 1)},
		{name: "parent", body: strings.Replace(result, "archive 雪.tar.gz", "..", 1)},
		{name: "path instead of basename", body: strings.Replace(result, "archive 雪.tar.gz", "dir/archive.tar.gz", 1)},
		{name: "NUL in basename", body: strings.Replace(result, "archive 雪.tar.gz", `archive\u0000.tar.gz`, 1)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.EscapedPath() != "/panel/api/client/servers/instance%20one/files/compress" || r.URL.RawQuery != "" {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				for key, want := range map[string]string{
					"Authorization": "Bearer test-key",
					"Content-Type":  "application/json",
					"Accept":        "application/json",
					"User-Agent":    "Crocgodyl v" + Version,
				} {
					if got := r.Header.Get(key); got != want {
						t.Errorf("%s = %q, want %q", key, got, want)
					}
				}
				var got CompressDescriptor
				if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&got); err != nil || !reflect.DeepEqual(got, selection) {
					t.Errorf("selection = %+v (%v), want %+v", got, err, selection)
				}

				if tt.location != "" {
					w.Header().Set("Location", tt.location)
				}
				if tt.gzip {
					w.Header().Set("Content-Encoding", "gzip")
				}
				if tt.status != 0 {
					w.WriteHeader(tt.status)
				}
				if tt.gzip {
					z := gzip.NewWriter(w)
					if _, err := io.WriteString(z, tt.body); err != nil {
						t.Error(err)
					}
					if err := z.Close(); err != nil {
						t.Error(err)
					}
				} else if tt.body != "" {
					if _, err := io.WriteString(w, tt.body); err != nil {
						t.Error(err)
					}
				}
			}))
			defer server.Close()

			transport := server.Client().Transport
			calls := 0
			client := Client{PanelURL: server.URL + "/panel/", ApiKey: "test-key", Http: &http.Client{
				Timeout: 2 * time.Second,
				Transport: compressionTestTransport(func(r *http.Request) (*http.Response, error) {
					calls++
					if r.GetBody != nil || r.ContentLength <= 0 {
						t.Error("expected a non-replayable request with a nonempty body")
					}
					return transport.RoundTrip(r)
				}),
				CheckRedirect: func(*http.Request, []*http.Request) error {
					t.Error("unexpected redirect attempt")
					return http.ErrUseLastResponse
				},
			}}

			got, err := client.CompressServerFilesWithResult(t.Context(), "instance one", selection)
			if calls != 1 {
				t.Errorf("transport calls = %d, want 1", calls)
			}
			switch {
			case tt.wantFile:
				if err != nil || got == nil || got.Name != "archive 雪.tar.gz" || got.Size != 42 || !got.IsFile || got.IsSymlink {
					t.Fatalf("file = %+v, error = %v", got, err)
				}
			case tt.status != 0:
				var responseErr *FileResponseError
				if got != nil || !errors.As(err, &responseErr) || responseErr.StatusCode != tt.status {
					t.Fatalf("file = %+v, error = %v; want FileResponseError with status %d", got, err, tt.status)
				}
			default:
				if got != nil || err == nil {
					t.Fatalf("invalid result accepted: file = %+v, error = %v", got, err)
				}
			}
		})
	}
}

func TestCompressServerFilesWithResultContext(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"object":"file_object","attributes":{"name":"archive.tar.gz","is_file":true,"is_symlink":false}}`)
	}))
	defer server.Close()
	client := Client{PanelURL: server.URL, Http: &http.Client{Timeout: 2 * time.Second}}
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	expired, stop := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer stop()
	for _, tt := range []struct {
		name string
		ctx  context.Context
		want error
	}{
		{name: "canceled", ctx: canceled, want: context.Canceled},
		{name: "deadline", ctx: expired, want: context.DeadlineExceeded},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, err := client.CompressServerFilesWithResult(tt.ctx, "server", CompressDescriptor{Root: "/", Files: []string{"entry"}})
			if got != nil || !errors.Is(err, tt.want) {
				t.Fatalf("file = %+v, error = %v, want %v", got, err, tt.want)
			}
		})
	}
}

func TestCompressServerFilesLegacy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/client/servers/server/files/compress" {
			t.Errorf("request = %s %s", r.Method, r.URL)
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = io.WriteString(w, "no file object")
	}))
	defer server.Close()
	client := Client{PanelURL: server.URL, Http: &http.Client{Timeout: 2 * time.Second}}
	if err := client.CompressServerFiles("server", CompressDescriptor{Root: "/", Files: []string{"entry"}}); err != nil {
		t.Fatalf("legacy compression rejected the accepted response: %v", err)
	}
}
