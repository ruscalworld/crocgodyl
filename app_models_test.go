package crocgodyl

import (
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

type applicationTestTransport func(*http.Request) (*http.Response, error)

func (rt applicationTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return rt(r)
}

func applicationReturning(t *testing.T, path, body string) *Application {
	t.Helper()
	app, err := NewApp("https://panel.invalid", "key")
	if err != nil {
		t.Fatal(err)
	}
	app.Http.Transport = applicationTestTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Path != path {
			t.Errorf("got %s %s, want GET %s", r.Method, r.URL.Path, path)
		}
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})
	return app
}

func TestGetEggStartupConfig(t *testing.T) {
	for _, tt := range []struct {
		name, startup string
		want          EggStartupConfig
		wantErr       bool
	}{
		{name: "string", startup: `{"done":"Server \u0022started\u0022"}`, want: EggStartupConfig{Done: []string{`Server "started"`}}},
		{name: "array", startup: `{"done":["one","two"],"userInteraction":["EULA"]}`, want: EggStartupConfig{Done: []string{"one", "two"}, UserInteraction: []string{"EULA"}}},
		{name: "null done", startup: `{"done":null}`},
		{name: "missing done", startup: `{"userInteraction":["EULA"]}`, want: EggStartupConfig{UserInteraction: []string{"EULA"}}},
		{name: "null config", startup: `null`},
		{name: "empty object", startup: `{}`},
		{name: "empty PHP array", startup: `[]`},
		{name: "wrong done type", startup: `{"done":1}`, wantErr: true},
		{name: "wrong config type", startup: `"done"`, wantErr: true},
		{name: "non-empty array", startup: `[{}]`, wantErr: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := applicationReturning(t, "/api/application/nests/3/eggs/7", `{"attributes":{"id":7,"startup":"run","config":{"startup":`+tt.startup+`,"stop":"stop"}}}`)
			egg, err := app.GetEgg(3, 7)
			if tt.wantErr {
				if err == nil {
					t.Fatal("got no error")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if egg.ID != 7 || egg.Startup != "run" || egg.Config.Stop != "stop" {
				t.Errorf("unexpected egg: %+v", egg)
			}
			if !reflect.DeepEqual(egg.Config.Startup, tt.want) {
				t.Errorf("got %#v, want %#v", egg.Config.Startup, tt.want)
			}
		})
	}
}

func TestGetServerSkipScripts(t *testing.T) {
	yes, no := true, false
	for _, tt := range []struct {
		name, field string
		want        *bool
	}{
		{"on", `,"skip_scripts":true`, &yes},
		{"off", `,"skip_scripts":false`, &no},
		{"not reported", ``, nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			app := applicationReturning(t, "/api/application/servers/42", `{"attributes":{"egg":7,"container":{"startup_command":"run","image":"game:v1"`+tt.field+`}}}`)
			server, err := app.GetServer(42)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(server.Container.SkipScripts, tt.want) {
				t.Errorf("got %v, want %v", server.Container.SkipScripts, tt.want)
			}
			want := &ServerStartupDescriptor{Startup: "run", Egg: 7, Image: "game:v1", SkipScripts: tt.want != nil && *tt.want}
			if got := server.StartupDescriptor(); !reflect.DeepEqual(got, want) {
				t.Errorf("got descriptor %+v, want %+v", got, want)
			}
		})
	}
}
