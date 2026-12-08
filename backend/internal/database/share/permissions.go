package share

import (
	"errors"
	"fmt"

	"github.com/gtsteffaniak/filebrowser/backend/internal/database/users"
)

// ErrUploadShareOwnerLacksCreate is returned when an upload share is requested but the owner
// cannot create files on the source.
var ErrUploadShareOwnerLacksCreate = errors.New("owner is not allowed to create files in this source")

// FilePermissions maps share settings to per-source file operation flags.
func (l *Share) FilePermissions() users.SourceFilePermissions {
	return users.SourceFilePermissions{
		View:     !l.DisableFileViewer,
		Download: !l.DisableDownload,
		Modify:   l.AllowModify,
		Delete:   l.AllowDelete,
		Create:   l.AllowCreate,
	}
}

// EffectiveFilePermissions returns share-scoped permissions when link is active,
// otherwise resolves permissions from the authenticated user.
func EffectiveFilePermissions(user *users.User, link *Share, sourceName string) (users.SourceFilePermissions, error) {
	if link != nil && link.Hash != "" {
		return link.FilePermissions(), nil
	}
	if user == nil {
		return users.DenyAllSourceFilePermissions(), fmt.Errorf("user context not set")
	}
	return user.FilePermsForSourceName(sourceName)
}

// ClampShareEditable limits client-requested share flags to what the owner is allowed on the source.
// It returns ErrUploadShareOwnerLacksCreate when shareType is upload but the owner cannot create on the source.
func ClampShareEditable(ownerPerms users.SourceFilePermissions, editable *ShareEditable) error {
	if editable == nil {
		return nil
	}
	editable.AllowModify = editable.AllowModify && ownerPerms.Modify
	editable.AllowCreate = editable.AllowCreate && ownerPerms.Create
	editable.AllowDelete = editable.AllowDelete && ownerPerms.Delete
	editable.AllowReplacements = editable.AllowReplacements && ownerPerms.Modify
	if !ownerPerms.Download {
		editable.DisableDownload = true
	}
	if !ownerPerms.View {
		editable.DisableFileViewer = true
		editable.EnableOnlyOffice = false
	}
	if editable.ShareType == "upload" && !ownerPerms.Create {
		return ErrUploadShareOwnerLacksCreate
	}
	return nil
}

// PublicUploadAllowed reports whether public upload or pause should proceed for a persisted share.
// Stored allowCreate is used when true. Legacy upload shares may have allowCreate false while the
// owner still has create on the source; those remain allowed without mutating stored fields.
func PublicUploadAllowed(link *Share, ownerPerms users.SourceFilePermissions) bool {
	if link == nil {
		return false
	}
	if link.AllowCreate {
		return true
	}
	return link.ShareType == "upload" && ownerPerms.Create
}
