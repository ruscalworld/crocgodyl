package crocgodyl

import (
	"errors"
	"net/http"
	"testing"
)

func TestDownloadServerFileWindowsBasename(t *testing.T) {
	for _, tt := range []struct{ name, basename string }{
		{"backslash is not part of a local filename", `archive\report.bin`},
		{"colon is not part of a local filename", "report:summary.txt"},
		{"reserved device name", "NUL.txt"},
		// filepath.Localize does not check all Win32 filename restrictions.
		{"question mark is not part of a local filename", "report?.bin"},
		{"asterisk is not part of a local filename", "report*.bin"},
		{"pipe is not part of a local filename", "report|summary.bin"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			file := "logs/" + tt.basename
			calls := 0
			c := &Client{
				PanelURL: "http://panel.fixture.invalid",
				ApiKey:   testPanelKey,
				Http: &http.Client{Transport: testFileRoundTrip(func(*http.Request) (*http.Response, error) {
					calls++
					return nil, errors.New("test transport blocks all Panel requests")
				})},
			}

			// Only construction is under test. Never execute the downloader.
			downloader, err := c.DownloadServerFile(testServerID, file)
			if downloader != nil || err == nil {
				t.Errorf("got downloader=%v and error=%v; want error and no invalid downloader", downloader != nil, err)
			}
			if calls != 0 {
				t.Errorf("attempted %d Panel requests; want rejection before contacting Panel", calls)
			}
		})
	}
}
