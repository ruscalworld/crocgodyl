package crocgodyl

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDownloaderExecuteRetainsSelectedDirectory(t *testing.T) {
	const (
		name    = "report.bin"
		content = "download fixture"
		source  = "http://fixture.invalid/report"
	)
	root := t.TempDir()
	selected := filepath.Join(root, "selected")
	renamed := filepath.Join(root, "renamed")
	if err := os.Mkdir(selected, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(selected)

	calls := 0
	client := &Client{Http: &http.Client{Transport: testFileRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != http.MethodGet || r.URL.String() != source {
			t.Error("unexpected request to synthetic download transport")
			return nil, errors.New("unexpected synthetic request")
		}
		if err := os.Rename(selected, renamed); err != nil {
			t.Errorf("rename selected fixture directory: %v", err)
			return nil, err
		}
		if err := os.Mkdir(selected, 0o700); err != nil {
			t.Errorf("create replacement fixture directory: %v", err)
			return nil, err
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(content))}, nil
	})}}
	downloader := &Downloader{client: client, Name: name, Path: "remote/" + name, url: source}
	err := downloader.Execute()
	if calls != 1 {
		t.Errorf("attempted acquisition %d times; want 1", calls)
	}
	if _, statErr := os.Lstat(filepath.Join(selected, name)); !errors.Is(statErr, fs.ErrNotExist) {
		t.Errorf("Lstat in replacement directory = %v; want file not to exist", statErr)
	}
	if err == nil {
		data, readErr := os.ReadFile(filepath.Join(renamed, name))
		if readErr != nil || string(data) != content {
			t.Errorf("successful execution did not write the selected directory: bytes=%q, err=%v", data, readErr)
		}
	}
}
