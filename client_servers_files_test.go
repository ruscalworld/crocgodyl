package crocgodyl

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const (
	testServerID = "1a2b3c4d"
	testFilesAPI = "/api/client/servers/" + testServerID + "/files/"
	testPanelKey = "fixture-panel-key"
	testToken    = "fixture-signed-token"
	testDetail   = "fixture-private-diagnostic"
	testVolume   = "/synthetic/wings/volumes/" + testServerID
	testParent   = " профиль/世界 +%2F & "
	testFile     = testParent + "/данные +%20 % #?.bin "
	testEntry    = `{"object":"file_object","attributes":{"name":"report.bin","mode":"-rw-r--r--","size":123,"is_file":true,"is_symlink":false,"mimetype":"application/octet-stream"}}`
	testDirEntry = `{"object":"file_object","attributes":{"name":"report.bin","mode":"drwxr-xr-x","is_file":false,"is_symlink":false,"mimetype":"inode/directory"}}`
)

func TestListServerFiles(t *testing.T) {
	for _, tt := range []struct {
		name, directory, body string
		want                  []File
	}{
		{"root is empty", ".", testListing(""), nil},
		{"nested raw path preserves name bytes", testParent, testListing(testEntry + "," + strings.Replace(testDirEntry, "report.bin", "子目录", 1)), []File{
			{Name: "report.bin", Mode: "-rw-r--r--", Size: 123, IsFile: true, MimeType: "application/octet-stream"},
			{Name: "子目录", Mode: "drwxr-xr-x", MimeType: "inode/directory"},
		}},
		{"virtual path resembles physical volume", strings.TrimPrefix(testVolume, "/"), testListing(""), nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := testFileClient(t, "list", tt.directory, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, tt.body)
			})
			got, err := c.ListServerFiles(context.Background(), testServerID, tt.directory)
			if err != nil || len(got) != len(tt.want) {
				t.Fatalf("ListServerFiles returned %d entries, err=%v; want %d entries and no error", len(got), err, len(tt.want))
			}
			for i, want := range tt.want {
				if got[i] == nil || got[i].File != want {
					t.Errorf("entry %d = %+v; want %+v", i, got[i], want)
				}
			}
		})
	}
}

func TestGetServerFileDownloadURL(t *testing.T) {
	for _, tt := range []struct{ name, file string }{
		{"root file", "report.bin"},
		{"nested raw path preserves name bytes", testFile},
		{"virtual path resembles physical volume", strings.TrimPrefix(testVolume, "/") + "/report.bin"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			link := testUnusedTarget(t) + "/download/file?token=" + testToken + "&other=%2B"
			c := testFileClient(t, "download", tt.file, func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, testSignedURL(link))
			})
			got, err := c.GetServerFileDownloadURL(context.Background(), testServerID, tt.file)
			if err != nil || got != link {
				t.Fatalf("GetServerFileDownloadURL = %q, %v; want unchanged signed URL and no error", got, err)
			}
		})
	}
}

func TestDownloadServerFile(t *testing.T) {
	const (
		rawName = "данные +%2F.bin"
		symlink = `{"object":"file_object","attributes":{"name":"report.bin","mode":"Lrwxrwxrwx","is_file":true,"is_symlink":true}}`
		fifo    = `{"object":"file_object","attributes":{"name":"report.bin","mode":"prw-r--r--","is_file":true,"is_symlink":false}}`
	)
	for _, tt := range []struct {
		name, file, parent, entries, localName string
	}{
		{"same basename directory in unrelated root", "logs/archive/report.bin", "logs/archive", testEntry, "report.bin"},
		{"raw remote name is signed and localized separately", "logs/archive/" + rawName, "logs/archive",
			strings.Replace(testEntry, "report.bin", rawName, 1), rawName},
		{"matching directory in requested parent", "report.bin", ".", testDirEntry, ""},
		{"missing exact entry in empty directory", "report.bin", ".", "", ""},
		{"similar names do not confirm exact entry", "report.bin", ".",
			strings.Replace(testEntry, "report.bin", "report.bin.bak", 1) + "," + strings.Replace(testEntry, "report.bin", "REPORT.bin", 1), ""},
		{"same name symlink marked as file", "report.bin", ".", symlink, ""},
		{"same name FIFO marked as file", "report.bin", ".", fifo, ""},
		{"same name entry not marked as file", "report.bin", ".", strings.Replace(testEntry, `"is_file":true`, `"is_file":false`, 1), ""},
		{"same name regular entry flagged as symlink", "report.bin", ".", strings.Replace(testEntry, `"is_symlink":false`, `"is_symlink":true`, 1), ""},
		{"duplicate exact regular entries", "report.bin", ".", testEntry + "," + testEntry, ""},
		{"duplicate exact regular and directory entries", "report.bin", ".", testEntry + "," + testDirEntry, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			link := testUnusedTarget(t) + "/download/file?token=" + testToken
			var calls atomic.Int32
			c := testPanelClient(t, func(w http.ResponseWriter, r *http.Request) {
				switch n := calls.Add(1); {
				case n == 1 && r.URL.Path == testFilesAPI+"list":
					gotParent := testPanelPath(t, r, "list")
					if gotParent != testVirtualPath(tt.parent) {
						t.Errorf("listed %q instead of parent %q", gotParent, tt.parent)
					}
					// An incorrect root request still receives the real root
					// fixture, so the old implementation rejects report.bin.
					entries := tt.entries
					if gotParent == "/" && tt.parent != "." {
						entries = testDirEntry
					}
					fmt.Fprint(w, testListing(entries))
				case n == 2 && tt.localName != "" && r.URL.Path == testFilesAPI+"download":
					testCheckPath(t, r, "download", tt.file)
					fmt.Fprint(w, testSignedURL(link))
				default:
					t.Errorf("unexpected Panel request %d: %s %s", n, r.Method, r.URL.Path)
					w.WriteHeader(http.StatusBadRequest)
				}
			})
			got, err := c.DownloadServerFile(testServerID, tt.file)
			if tt.localName == "" {
				if got != nil || err == nil || calls.Load() != 1 {
					t.Fatalf("DownloadServerFile returned downloader=%v, err=%v, calls=%d; want error after one list request and no signing", got != nil, err, calls.Load())
				}
				return
			}
			if err != nil || got == nil {
				t.Fatalf("DownloadServerFile returned downloader=%v, err=%v; want downloader for nested file", got != nil, err)
			}
			if got.URL() != link || got.Name != tt.localName || got.Path != tt.file || got.Client() != c || calls.Load() != 2 {
				t.Error("downloader did not preserve its client, file name, original path and signed URL after list and signing")
			}
		})
	}
}

func TestDownloaderExecuteWritesNewDestination(t *testing.T) {
	const (
		name    = "report.bin"
		content = "\x00report\r\n\xff"
		source  = "http://fixture.invalid/report"
	)
	t.Chdir(t.TempDir())

	calls := 0
	client := &Client{Http: &http.Client{Transport: testFileRoundTrip(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.Method != http.MethodGet || req.URL.String() != source {
			t.Error("unexpected request to synthetic download transport")
			return nil, errors.New("unexpected synthetic request")
		}
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(content))}, nil
	})}}
	downloader := &Downloader{client: client, Name: name, Path: "remote/archive/" + name, url: source}
	if err := downloader.Execute(); err != nil {
		t.Fatalf("Execute returned an error for an unused destination: %v", err)
	}
	if calls != 1 {
		t.Errorf("attempted acquisition %d times; want 1", calls)
	}
	if got, err := os.ReadFile(name); err != nil || string(got) != content {
		t.Errorf("written bytes = %q, err = %v; want %q and no error", got, err, content)
	}
}

func TestDownloaderExecuteRejectsExistingDestination(t *testing.T) {
	const (
		name     = "report.bin"
		original = "existing local bytes"
		fixture  = "http://fixture.invalid/report"
	)
	for _, tt := range []struct {
		name      string
		exists    bool
		wantCalls int
	}{
		{"exists before acquisition", true, 0},
		{"appears during acquisition", false, 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Chdir(t.TempDir())
			if tt.exists {
				if err := os.WriteFile(name, []byte(original), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			calls := 0
			c := &Client{Http: &http.Client{Transport: testFileRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				if tt.exists || r.Method != http.MethodGet || r.URL.String() != fixture {
					return nil, errors.New("unexpected request to synthetic download transport")
				}
				if err := os.WriteFile(name, []byte(original), 0o600); err != nil {
					t.Errorf("create fixture during acquisition: %v", err)
					return nil, err
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("download bytes"))}, nil
			})}}
			// Only Name identifies the local destination; Path is a Panel path.
			downloader := &Downloader{client: c, Name: name, Path: "remote/archive/" + name, url: fixture}
			if err := downloader.Execute(); !errors.Is(err, fs.ErrExist) {
				t.Errorf("Execute error = %v; want an existing-file error", err)
			}
			if calls != tt.wantCalls {
				t.Errorf("attempted acquisition %d times; want %d", calls, tt.wantCalls)
			}
			if contents, err := os.ReadFile(name); err != nil || string(contents) != original {
				t.Errorf("existing local file changed: bytes=%q, err=%v", contents, err)
			}
		})
	}
}

func TestServerFileInvalidPanelResponses(t *testing.T) {
	link := "https://wings.invalid/download/file?token=" + testToken
	for _, tt := range []struct{ name, operation, body string }{
		{"malformed list JSON", "list", `{"object":"list","data":[`},
		{"unknown list object", "list", `{"object":"server","data":[]}`},
		{"missing list data", "list", `{"object":"list"}`},
		{"null list data", "list", `{"object":"list","data":null}`},
		{"unknown entry object", "list", testListing(strings.Replace(testEntry, `"file_object"`, `"backup"`, 1))},
		{"null attributes", "list", testListing(`{"object":"file_object","attributes":null}`)},
		{"empty name", "list", testListing(strings.Replace(testEntry, `"report.bin"`, `""`, 1))},
		{"missing is_file", "list", testListing(strings.Replace(testEntry, `"is_file":true,`, "", 1))},
		{"missing is_symlink", "list", testListing(strings.Replace(testEntry, `"is_symlink":false,`, "", 1))},
		{"null is_symlink", "list", testListing(strings.Replace(testEntry, `"is_symlink":false`, `"is_symlink":null`, 1))},
		{"invalid file mode", "list", testListing(testEntry + "," + strings.Replace(testEntry, "-rw-r--r--", "uurw-r--r--", 1))},
		{"malformed signing JSON", "download", `{"object":"signed_url","attributes":{"url":"` + link},
		{"unknown signed URL object", "download", strings.Replace(testSignedURL(link), `"signed_url"`, `"server"`, 1)},
		{"missing URL", "download", `{"object":"signed_url","attributes":{}}`},
		{"non-string URL", "download", `{"object":"signed_url","attributes":{"url":17}}`},
		{"relative URL", "download", testSignedURL("/download/file?token=" + testToken)},
		{"non HTTP URL", "download", testSignedURL(strings.Replace(link, "https:", "ftp:", 1))},
		{"invalid host", "download", testSignedURL(strings.Replace(link, "wings.invalid", "[not-ipv6.invalid]", 1))},
		{"credentials in URL", "download", testSignedURL(strings.Replace(link, "wings.invalid", testDetail+"@wings.invalid", 1))},
		{"wrong Wings route", "download", testSignedURL(strings.Replace(link, "/download/file", "/download/backup", 1))},
		{"missing token", "download", testSignedURL(strings.SplitN(link, "?", 2)[0])},
		{"empty token", "download", testSignedURL(strings.TrimSuffix(link, testToken))},
		{"malformed query", "download", testSignedURL(link + "&broken=%zz")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c := testFileClient(t, tt.operation, "nested", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, tt.body)
			})
			err := testFailedFileOperation(t, c, context.Background(), tt.operation, "nested")
			testSafeFileError(t, err, link)
		})
	}
}

func TestServerFileHTTPFailures(t *testing.T) {
	for _, operation := range []string{"list", "download"} {
		t.Run(operation, func(t *testing.T) {
			for _, tt := range []struct {
				name              string
				status            int
				malformedLocation bool
			}{
				{"forbidden", http.StatusForbidden, false},
				{"not found", http.StatusNotFound, false},
				{"ambiguous server error", http.StatusInternalServerError, false},
				{"redirect", http.StatusTemporaryRedirect, false},
				{"redirect with malformed Location", http.StatusTemporaryRedirect, true},
			} {
				t.Run(tt.name, func(t *testing.T) {
					location := testUnusedTarget(t) + "/download/file?token=" + testToken
					if tt.malformedLocation {
						location = strings.Replace(location, "/download/file", "/"+testDetail+"%zz", 1)
					}
					c := testFileClient(t, operation, "nested", func(w http.ResponseWriter, _ *http.Request) {
						if tt.status == http.StatusTemporaryRedirect {
							w.Header().Set("Location", location)
						}
						w.WriteHeader(tt.status)
						fmt.Fprintf(w, `{"errors":[{"detail":%q}]}`, testDetail+" "+location)
					})
					var checkedRedirect atomic.Bool
					c.Http.CheckRedirect = func(*http.Request, []*http.Request) error {
						checkedRedirect.Store(true)
						return nil
					}
					err := testFailedFileOperation(t, c, context.Background(), operation, "nested")
					testSafeFileError(t, err, location)
					var responseErr *FileResponseError
					if !errors.As(err, &responseErr) || responseErr.StatusCode != tt.status {
						t.Errorf("got error %T (%v); want FileResponseError with status %d", err, err, tt.status)
					}
					if checkedRedirect.Load() {
						t.Error("called the caller's redirect policy instead of refusing the redirect")
					}
					if tt.status == http.StatusTemporaryRedirect {
						if c.Http.CheckRedirect == nil || c.Http.CheckRedirect(nil, nil) != nil || !checkedRedirect.Load() {
							t.Error("SDK changed the caller's redirect policy")
						}
					}
				})
			}
		})
	}
}

func TestServerFileRequestCancellation(t *testing.T) {
	for _, operation := range []string{"list", "download"} {
		t.Run(operation, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			c := testFileClient(t, operation, "nested", func(w http.ResponseWriter, r *http.Request) {
				// Cancel only after Panel has received the request. Do not
				// send a response while the client still sees it as active.
				cancel()
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
					w.WriteHeader(http.StatusGatewayTimeout)
				}
			})
			err := testFailedFileOperation(t, c, ctx, operation, "nested")
			testSafeFileError(t, err, testFilesAPI)
			if !errors.Is(err, context.Canceled) {
				t.Errorf("got %v; want context.Canceled", err)
			}
			if ctx.Err() != context.Canceled {
				t.Error("request never reached Panel before returning")
			}
		})
	}
}

func TestServerFileTransportFailure(t *testing.T) {
	for _, operation := range []string{"list", "download"} {
		t.Run(operation, func(t *testing.T) {
			c := testPanelClient(t, func(w http.ResponseWriter, r *http.Request) {
				t.Error("request bypassed the SDK's configured transport")
				w.WriteHeader(http.StatusBadRequest)
			})
			var calls int
			c.Http.Transport = testFileRoundTrip(func(r *http.Request) (*http.Response, error) {
				calls++
				testCheckPath(t, r, operation, "nested")
				return nil, errors.New(testDetail + " " + testPanelKey + " " + testToken)
			})
			err := testFailedFileOperation(t, c, context.Background(), operation, "nested")
			testSafeFileError(t, err, testFilesAPI)
			if calls != 1 {
				t.Errorf("transport called %d times; want once", calls)
			}
		})
	}
}

func TestServerFileExpandedResponseLimit(t *testing.T) {
	for _, op := range []struct {
		operation string
		limit     int
	}{
		{"list", 8 << 20},
		{"download", 64 << 10},
	} {
		operation := op.operation
		t.Run(operation, func(t *testing.T) {
			for _, tt := range []struct {
				name         string
				padding      int
				expandedSize int
				rawGzip      bool
				wantError    bool
			}{
				{name: "small gzip succeeds"},
				{name: "oversized decompressed gzip is rejected without reading it all", padding: 32 << 20, wantError: true},
				{name: "raw gzip at decompressed limit succeeds", expandedSize: op.limit, rawGzip: true},
				{name: "raw gzip one decompressed byte over limit is rejected", expandedSize: op.limit + 1, rawGzip: true, wantError: true},
			} {
				t.Run(tt.name, func(t *testing.T) {
					link := testUnusedTarget(t) + "/download/file?token=" + testToken
					payload := testListing(testEntry)
					if operation == "download" {
						payload = testSignedURL(link)
					}
					padding := tt.padding
					if tt.expandedSize != 0 {
						padding = tt.expandedSize - len(payload)
					}
					wire := testGzipResponse(t, payload, padding)
					if tt.rawGzip && len(wire) >= op.limit {
						t.Fatal("compressed fixture must be smaller than the expanded response limit")
					}
					c := testFileClient(t, operation, "nested", func(w http.ResponseWriter, _ *http.Request) {
						w.Header().Set("Content-Encoding", "gzip")
						w.Write(wire)
					})
					var body *testCountedBody
					transport := c.Http.Transport
					if tt.rawGzip {
						raw := transport.(*http.Transport).Clone()
						raw.DisableCompression = true
						t.Cleanup(raw.CloseIdleConnections)
						transport = raw
					}
					c.Http.Transport = testFileRoundTrip(func(r *http.Request) (*http.Response, error) {
						resp, err := transport.RoundTrip(r)
						if err == nil {
							if tt.rawGzip && (resp.Uncompressed || resp.Header.Get("Content-Encoding") != "gzip") {
								t.Error("custom transport did not return the raw gzip response")
							}
							body = &testCountedBody{ReadCloser: resp.Body}
							resp.Body = body
						}
						return resp, err
					})
					ctx := context.Background()
					switch {
					case tt.wantError:
						err := testFailedFileOperation(t, c, ctx, operation, "nested")
						testSafeFileError(t, err, link)
					case operation == "list":
						got, err := c.ListServerFiles(ctx, testServerID, "nested")
						if err != nil || len(got) != 1 || got[0] == nil || got[0].Name != "report.bin" {
							t.Errorf("small gzip listing returned %v, %v; want report.bin", got, err)
						}
					default:
						got, err := c.GetServerFileDownloadURL(ctx, testServerID, "nested")
						if err != nil || got != link {
							t.Errorf("small gzip signing returned %q, %v; want unchanged signed URL", got, err)
						}
					}
					if body == nil || body.read <= 0 {
						t.Error("response body was not read via the configured transport")
					} else if tt.rawGzip && body.read > len(wire) {
						t.Error("custom transport did not expose compressed bytes")
					} else if !tt.rawGzip && tt.wantError && body.read >= padding+len(payload) {
						t.Error("SDK read the entire oversized response before rejecting it")
					}
				})
			}
		})
	}
}

func testListing(entries string) string {
	return `{"object":"list","data":[` + entries + `]}`
}

func testSignedURL(link string) string {
	return fmt.Sprintf(`{"object":"signed_url","attributes":{"url":%q}}`, link)
}

func testPanelClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c, err := NewClient(server.URL, testPanelKey)
	if err != nil {
		t.Fatal(err)
	}
	c.Http = server.Client()
	c.Http.Timeout = 3 * time.Second
	return c
}

func testFileClient(t *testing.T, operation, file string, reply http.HandlerFunc) *Client {
	t.Helper()
	var calls atomic.Int32
	c := testPanelClient(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) != 1 || r.URL.Path != testFilesAPI+operation {
			t.Errorf("unexpected Panel request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		testCheckPath(t, r, operation, file)
		w.Header().Set("Content-Type", "application/json")
		reply(w, r)
	})
	t.Cleanup(func() {
		if got := calls.Load(); got != 1 {
			t.Errorf("Panel got %d requests; want exactly one %s request", got, operation)
		}
	})
	return c
}

func testUnusedTarget(t *testing.T) string {
	t.Helper()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("SDK must not follow redirects or fetch the signed file")
		if r.Header.Get("Authorization") != "" {
			t.Error("SDK forwarded authorization to the download target")
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(target.Close)
	return target.URL
}

func testCheckPath(t *testing.T, r *http.Request, operation, requested string) {
	t.Helper()
	virtual := testVirtualPath(requested)
	if got := testPanelPath(t, r, operation); got != virtual {
		t.Errorf("Panel/Wings %s selects %q; want %q", operation, got, virtual)
	}
}

func testVirtualPath(requested string) string {
	if requested == "." {
		return "/"
	}
	return "/" + requested
}

var testPathEscape = regexp.MustCompile(`%[0-9a-fA-F]{2}`)

func testPanelPath(t *testing.T, r *http.Request, operation string) string {
	t.Helper()
	if r.Method != http.MethodGet || r.URL.Path != testFilesAPI+operation ||
		r.Header.Get("Authorization") != "Bearer "+testPanelKey || r.Header.Get("Accept") != "application/json" {
		t.Errorf("unexpected Panel %s request: method=%s path=%s or incorrect headers", operation, r.Method, r.URL.Path)
	}
	key := "directory"
	if operation == "download" {
		key = "file"
	}
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(params) != 1 || len(params[key]) != 1 {
		t.Errorf("want exactly one valid %q query parameter, got %q (%v)", key, r.URL.RawQuery, err)
		return ""
	}
	// Query decoding treats '+' as space, and Laravel trims the parameter.
	// Only the signing controller then calls PHP rawurldecode, leaving '+'
	// and stray percent characters alone. Model upstream effects, not wire spelling.
	value := strings.TrimSpace(params.Get(key))
	if operation == "download" {
		value = testPathEscape.ReplaceAllStringFunc(value, func(escaped string) string {
			decoded, _ := url.PathUnescape(escaped)
			return decoded
		})
		// Preserve the file components in the claim itself, not only the
		// resolved path. Do not let path.Join hide rewritten components.
		if claim := strings.TrimPrefix(strings.TrimPrefix(value, "./"), "/"); claim != strings.TrimPrefix(path.Join("/", value), "/") {
			t.Errorf("signing claim rewrites file components: %q", value)
		}
	}
	value = strings.TrimPrefix(value, testVolume)
	return path.Join("/", value)
}

func testFailedFileOperation(t *testing.T, c *Client, ctx context.Context, operation, requested string) error {
	t.Helper()
	if operation == "list" {
		files, err := c.ListServerFiles(ctx, testServerID, requested)
		if len(files) != 0 {
			t.Error("failed listing returned file entries")
		}
		return err
	}
	link, err := c.GetServerFileDownloadURL(ctx, testServerID, requested)
	if link != "" {
		t.Error("failed signing returned a URL")
	}
	return err
}

func testSafeFileError(t *testing.T, err error, private string) {
	t.Helper()
	if err == nil {
		t.Error("expected a file operation error, got nil")
		return
	}
	for i, marker := range []string{testDetail, testPanelKey, testToken, private} {
		if strings.Contains(err.Error(), marker) {
			t.Errorf("error exposes private fixture %d", i+1)
		}
	}
}

func testGzipResponse(t *testing.T, payload string, padding int) []byte {
	t.Helper()
	var wire bytes.Buffer
	zw := gzip.NewWriter(&wire)
	if _, err := io.WriteString(zw, payload); err != nil {
		t.Fatal(err)
	}
	// Fill with valid JSON whitespace: merely decoding a JSON prefix or
	// limiting the number of compressed bytes is not enough.
	chunk := bytes.Repeat([]byte(" "), 32<<10)
	for padding > 0 {
		n := len(chunk)
		if padding < n {
			n = padding
		}
		if _, err := zw.Write(chunk[:n]); err != nil {
			t.Fatal(err)
		}
		padding -= n
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return wire.Bytes()
}

type testCountedBody struct {
	io.ReadCloser
	read int
}

func (b *testCountedBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	b.read += n
	return n, err
}

type testFileRoundTrip func(*http.Request) (*http.Response, error)

func (f testFileRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}
