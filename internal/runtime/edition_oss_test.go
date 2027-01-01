package runtime

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDualEditionBrandAndWorkshopSettings(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("APPDATA", tmp)
	t.Setenv("AG_APPDATA", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	t.Setenv("LOCALAPPDATA", tmp)

	brand := editionBrandMap()
	if editionID == "oss" {
		if brand["appName"] != "TomoDesk" || brand["cliName"] != "tomo" {
			t.Fatalf("unexpected oss brand: %+v", brand)
		}
		if editionHasEmbeddedShim || len(shimGz) != 0 {
			t.Fatalf("OSS edition must not embed shim binary")
		}
		if editionLockOfficialSite || len(officialAccountSitesCopy()) != 0 {
			t.Fatalf("OSS edition must not lock official provider sites")
		}
		if brand["localProxyEnabled"] != true {
			t.Fatalf("OSS edition must expose localProxyEnabled=true, got %+v", brand["localProxyEnabled"])
		}
	} else if editionID == "ohlao" {
		if brand["cliName"] != "ohlao" || !editionLockOfficialSite {
			t.Fatalf("unexpected ohlao brand: %+v", brand)
		}
		if brand["localProxyEnabled"] != false {
			t.Fatalf("OHLAO commercial edition must keep localProxyEnabled=false")
		}
	}

	// Custom Workshop Source URL API: set HTTPS, reject loopback, then reset
	badRec := httptest.NewRecorder()
	apiSettingsWorkshopURL(badRec, httptest.NewRequest(http.MethodPost, "/api/settings/workshop-url", bytes.NewBufferString(`{"url":"http://127.0.0.1:9999"}`)))
	if badRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 rejecting non-https/loopback workshop url, got %d", badRec.Code)
	}

	okRec := httptest.NewRecorder()
	apiSettingsWorkshopURL(okRec, httptest.NewRequest(http.MethodPost, "/api/settings/workshop-url", bytes.NewBufferString(`{"url":"https://craft.nisoogo.cv/"}`)))
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200 setting custom workshop url, got %d: %s", okRec.Code, okRec.Body.String())
	}
	if !isAllowedWorkshopURL("https://craft.nisoogo.cv/workshop-index.json") {
		t.Fatalf("expected custom workshop host allowed")
	}

	// Sponsor toggle API
	spRec := httptest.NewRecorder()
	apiSettingsSponsor(spRec, httptest.NewRequest(http.MethodPost, "/api/settings/sponsor", bytes.NewBufferString(`{"hide":true}`)))
	if spRec.Code != http.StatusOK {
		t.Fatalf("expected 200 toggling sponsor, got %d", spRec.Code)
	}
	var spOut struct {
		OK          bool `json:"ok"`
		HideSponsor bool `json:"hideSponsor"`
	}
	if err := json.Unmarshal(spRec.Body.Bytes(), &spOut); err != nil || !spOut.OK || !spOut.HideSponsor {
		t.Fatalf("unexpected sponsor response: %s", spRec.Body.String())
	}

	// Reset custom workshop URL & sponsor state
	resetRec := httptest.NewRecorder()
	apiSettingsWorkshopURL(resetRec, httptest.NewRequest(http.MethodPost, "/api/settings/workshop-url", bytes.NewBufferString(`{"url":""}`)))
	if resetRec.Code != http.StatusOK {
		t.Fatalf("expected 200 resetting workshop url, got %d", resetRec.Code)
	}
	apiSettingsSponsor(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/api/settings/sponsor", bytes.NewBufferString(`{"hide":false}`)))
}
