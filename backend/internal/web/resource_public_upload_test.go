package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/share"
)

func TestPublicUploadHandlerDeniesOverrideWhenReplacementsDisallowed(t *testing.T) {
	t.Parallel()

	d := &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType:         "upload",
					AllowCreate:       true,
					AllowReplacements: false,
				},
			},
		},
	}

	for _, query := range []string{"override=true", "action=override"} {
		req := httptest.NewRequest(http.MethodPost, "/public/api/resources?"+query, nil)
		status, err := publicUploadHandler(httptest.NewRecorder(), req, d)
		if status != http.StatusForbidden {
			t.Fatalf("query %q: expected 403, got %d", query, status)
		}
		if err == nil || err.Error() != "cannot overwrite files for this share" {
			t.Fatalf("query %q: unexpected err: %v", query, err)
		}
	}
}

func TestPublicUploadHandlerDeniesOverrideWhenStoredAllowReplacementsWasClamped(t *testing.T) {
	t.Parallel()

	// Simulates a persisted upload share whose allowReplacements was cleared by ClampShareEditable.
	d := &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType:         "upload",
					AllowCreate:       true,
					AllowReplacements: false,
				},
			},
			SourcePath: "/srv",
		},
	}

	req := httptest.NewRequest(http.MethodPost, "/public/api/resources?override=true", nil)
	status, err := publicUploadHandler(httptest.NewRecorder(), req, d)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 when clamped AllowReplacements is false, got %d", status)
	}
	if err == nil || err.Error() != "cannot overwrite files for this share" {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestPublicUploadHandlerDeniesUploadWhenUploadShareLacksAllowCreate(t *testing.T) {
	t.Parallel()

	d := &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType:   "upload",
					AllowCreate: false,
				},
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources", nil)
	status, err := publicUploadHandler(httptest.NewRecorder(), req, d)
	if status != http.StatusForbidden {
		t.Fatalf("expected 403 when upload share lacks AllowCreate, got %d", status)
	}
	if err == nil || err.Error() != "uploading is disabled for this share" {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestPublicUploadHandlerAllowsOverrideQueryWhenReplacementsAllowed(t *testing.T) {
	t.Parallel()

	d := &Context{
		Share: share.Share{
			ShareSettings: share.ShareSettings{
				FrontendShareInfo: share.FrontendShareInfo{
					ShareType:         "upload",
					AllowCreate:       true,
					AllowReplacements: true,
				},
			},
		},
	}
	req := httptest.NewRequest(http.MethodPost, "/public/api/resources?override=true", nil)
	status, _ := publicUploadHandler(httptest.NewRecorder(), req, d)
	if status == http.StatusForbidden {
		t.Fatal("expected override guard not to forbid when AllowReplacements is true")
	}
}
