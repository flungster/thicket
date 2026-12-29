package api

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v4"

	"github.com/flungster/thicket/apps/api/internal/auth"
	"github.com/flungster/thicket/apps/api/internal/httpx"
	"github.com/flungster/thicket/apps/api/internal/openapi"
)

// Every operation of the generated server refuses an anonymous caller, unless
// it is listed here. Adding a line here opens an endpoint to the internet.
func TestAnonymousAccess(t *testing.T) {
	open := map[string]bool{ // operation → also before setup
		"GetSetup": true, "PostSetup": true, "PostLogin": true,
		"GetSignupInfo": false, "PostSignup": false,
		// The maintenance flag stays reachable during a restore
		// (API§2.11 step 2), before and after setup alike.
		"GetMaintenance": true,
	}
	operations := reflect.TypeFor[openapi.StrictServerInterface]()
	for i := range operations.NumMethod() {
		name := operations.Method(i).Name
		beforeSetup, isOpen := open[name]
		delete(open, name)

		var want error
		if !isOpen {
			want = httpx.ErrUnauthenticated
		}
		checkAnonymous(t, name, true, want)
		if !beforeSetup {
			want = httpx.ErrSetupRequired
		}
		checkAnonymous(t, name, false, want)
	}
	for name := range open {
		t.Errorf("%s is not an operation", name)
	}
}

// checkAnonymous calls operation without a session and wants the error, or the
// handler to run when want is nil.
func checkAnonymous(t *testing.T, operation string, setupDone bool, want error) {
	t.Helper()
	gate := httpx.NewSetupGate(func() (bool, error) { return setupDone, nil })
	ran := false
	handler := checkAccess(auth.NewAuthenticator(nil), gate)(
		func(context.Context, http.ResponseWriter, *http.Request, any) (any, error) {
			ran = true
			return nil, nil
		}, operation)
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	if _, err := handler(r.Context(), httptest.NewRecorder(), r, nil); !errors.Is(err, want) || ran != (want == nil) {
		t.Errorf("%s (setup done: %v): error %v, handler ran: %v; want error %v", operation, setupDone, err, ran, want)
	}
}

// The access list and the contract say the same: an operation without
// `security` in openapi.yaml is open, every other one is not.
func TestAccessMatchesContract(t *testing.T) {
	doc, err := os.ReadFile("../../../../packages/api-schema/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var contract struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(doc, &contract); err != nil {
		t.Fatal(err)
	}
	got, want := map[string]bool{}, map[string]bool{}
	for name := range operationAccess {
		got[strings.ToLower(name)] = true
	}
	for _, methods := range contract.Paths {
		for method, node := range methods {
			if method == "parameters" {
				continue
			}
			var op struct {
				ID       string `yaml:"operationId"`
				Security []any  `yaml:"security"`
			}
			if err := node.Decode(&op); err != nil {
				t.Fatal(err)
			}
			if len(op.Security) == 0 {
				want[strings.ToLower(op.ID)] = true
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("open operations: access.go has %v, openapi.yaml has %v", got, want)
	}
}
