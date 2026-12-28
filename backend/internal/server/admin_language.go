package server

import (
	"context"

	"github.com/google/uuid"
	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/siteconfig"
	"hatamoto.dev/core/internal/user"
)

// adminLanguageSaver stores admin language choices through the user store and
// the site config.
type adminLanguageSaver struct {
	users *user.PostgresRepository
	site  *siteconfig.Store
}

var _ admin.AdminLanguageSaver = adminLanguageSaver{}

func (s adminLanguageSaver) SetUserLanguage(ctx context.Context, id uuid.UUID, tag string) error {
	return s.users.SetLanguage(ctx, id, tag)
}

func (s adminLanguageSaver) SetSiteAdminLanguage(ctx context.Context, tag string) error {
	return s.site.SetAdminLanguage(ctx, tag)
}
