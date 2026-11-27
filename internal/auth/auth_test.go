package auth

import (
	"context"
	"reflect"
	"testing"
)

// IAP_AUDIENCE accepts one audience or a comma-separated list.
func TestSplitAudiences(t *testing.T) {
	for in, want := range map[string][]string{
		"": nil,
		"/projects/1/locations/europe-west1/services/gcalm-web":                                       {"/projects/1/locations/europe-west1/services/gcalm-web"},
		" /projects/1/global/backendServices/42 , /projects/1/locations/europe-west1/services/web ,,": {"/projects/1/global/backendServices/42", "/projects/1/locations/europe-west1/services/web"},
	} {
		if got := splitAudiences(in); !reflect.DeepEqual(got, want) {
			t.Fatalf("splitAudiences(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestAudienceAllowed(t *testing.T) {
	expected := []string{"/projects/1/global/backendServices/42", "/projects/1/locations/europe-west1/services/web"}
	for aud, want := range map[string]bool{
		"/projects/1/global/backendServices/42":           true,
		"/projects/1/locations/europe-west1/services/web": true,
		"/projects/1/global/backendServices/43":           false,
		"/projects/1/global/backendServices/4":            false,
		"":                                                false,
	} {
		if got := audienceAllowed(aud, expected); got != want {
			t.Fatalf("audienceAllowed(%q) = %v, want %v", aud, got, want)
		}
	}
	if audienceAllowed("", []string{""}) {
		t.Fatal("an empty audience is never accepted")
	}
}

// An IAP authenticator without audience would accept any IAP token.
func TestNewIAPRequiresAudience(t *testing.T) {
	if _, err := NewIAP(context.Background(), " , "); err == nil {
		t.Fatal("NewIAP must refuse an empty audience list")
	}
}
