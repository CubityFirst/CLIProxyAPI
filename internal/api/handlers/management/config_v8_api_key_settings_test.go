package management

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestConfigV8APIKeySettingsPath(t *testing.T) {
	gin.SetMode(gin.TestMode)
	path := filepath.Join(t.TempDir(), "config.yaml")
	raw := "config-version: 8\nserver: {port: 8317}\naccess: {api-keys: [existing-key, friend-key]}\n"
	if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	h := &Handler{cfg: cfg, configFilePath: path}
	router := gin.New()
	for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
		router.Handle(method, "/v8/management/config/*path", h.ConfigV8)
	}
	do := func(method, url, body string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, httptest.NewRequest(method, url, strings.NewReader(body)))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s %s: status=%d body=%s", method, url, recorder.Code, recorder.Body.String())
		}
		return recorder
	}

	do(http.MethodPut, "/v8/management/config/access/api-key-settings",
		`[{"key":"friend-key","name":"Friend","excluded-credentials":["claude-main.json"]}]`)
	loaded, err := config.LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []config.APIKeySetting{{Key: "friend-key", Name: "Friend", ExcludedCredentials: []string{"claude-main.json"}}}
	if !reflect.DeepEqual(loaded.APIKeySettings, want) {
		t.Fatalf("api-key-settings = %+v, want %+v", loaded.APIKeySettings, want)
	}
	if !reflect.DeepEqual(loaded.APIKeys, []string{"existing-key", "friend-key"}) {
		t.Fatalf("writing settings changed the keys: %v", loaded.APIKeys)
	}
	if got := do(http.MethodGet, "/v8/management/config/access/api-key-settings", "").Body.String(); !strings.Contains(got, "claude-main.json") {
		t.Fatalf("GET api-key-settings = %s", got)
	}

	do(http.MethodDelete, "/v8/management/config/access/api-key-settings", "")
	loaded, err = config.LoadConfig(path)
	if err != nil || len(loaded.APIKeySettings) != 0 || len(loaded.APIKeys) != 2 {
		t.Fatalf("after delete: settings=%+v keys=%v err=%v", loaded.APIKeySettings, loaded.APIKeys, err)
	}
}
