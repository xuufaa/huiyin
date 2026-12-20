package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVisitorPageIncludesThreeLanguageChoices(t *testing.T) {
	handler, _ := testHandler(t, &fakeVerifier{}, 5)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("visitor page status=%d body=%s", response.Code, response.Body.String())
	}
	for _, expected := range []string{
		`id="language-switch"`,
		`data-lang="zh-CN" class="active"`,
		`data-lang="zh-TW"`,
		`data-lang="en"`,
		`简体</button>`,
		`繁體</button>`,
		`EN</button>`,
		`href="https://github.com/xuufaa/huiyin"`,
		`data-i18n="hostedBy"`,
		`/assets/i18n.js`,
	} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Errorf("visitor page missing %q", expected)
		}
	}
	if strings.Contains(response.Body.String(), "回音") {
		t.Fatal("visitor page still contains the old Chinese brand")
	}

	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/assets/i18n.js", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), `"zh-TW"`) ||
		!strings.Contains(response.Body.String(), `en: {`) ||
		!strings.Contains(response.Body.String(), "托管于惠音") ||
		!strings.Contains(response.Body.String(), "Hosted by Huiyin") {
		t.Fatalf("language translations asset status=%d body=%s", response.Code, response.Body.String())
	}
}
