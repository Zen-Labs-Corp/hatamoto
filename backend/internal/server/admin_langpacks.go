package server

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"hatamoto.dev/core/internal/admin"
	"hatamoto.dev/core/internal/config"
	"hatamoto.dev/core/internal/i18n"
	"hatamoto.dev/core/internal/jsonx"
	"hatamoto.dev/core/internal/packages"
)

var _ admin.LanguagePackAdmin = (*packageAdmin)(nil)

// LanguagePacks lists every installed language pack with its completeness.
// A pack that does not load now (signer no longer trusted, refused for good, or
// a transient read error) still shows, with Loaded false.
func (p *packageAdmin) LanguagePacks(ctx context.Context) ([]admin.LanguagePackInfo, error) {
	rows, err := p.mgr().Rows(ctx)
	if err != nil {
		return nil, err
	}
	loaded, lerr := p.mgr().LanguagePacks(ctx)
	if lerr != nil && !errors.Is(lerr, packages.ErrLanguagePackRead) {
		return nil, lerr
	}
	by := map[string]*packages.LanguagePack{}
	for _, l := range loaded {
		by[l.Row.Name] = l.Pack
	}
	var out []admin.LanguagePackInfo
	for _, r := range rows {
		if r.Kind != packages.KindLanguagePack {
			continue
		}
		in := admin.LanguagePackInfo{Name: r.Name, Version: r.Version, Signed: r.Signed(), Signer: p.signerLabel(r.SignerKeyID)}
		if lp := by[r.Name]; lp != nil {
			in.Tag, in.Loaded = lp.Tag, true
			in.Public = packText(i18n.Public(), lp.Public)
			in.Admin = packText(i18n.Admin(), lp.Admin)
		} else {
			var m packages.LanguagePackMeta
			if jsonx.Unmarshal(r.Manifest, &m) == nil && m.Tag != "" {
				in.Tag = m.Tag
			} else {
				in.Tag = r.Name
			}
			in.Unread = lerr != nil
		}
		out = append(out, in)
	}
	slices.SortFunc(out, func(a, b admin.LanguagePackInfo) int { return strings.Compare(a.Tag, b.Tag) })
	return out, nil
}

// packText measures f against cat and reports whether any of its text is
// served; a nil cat only reports that the file exists.
func packText(cat *i18n.Catalog, f *i18n.PackFile) admin.PackText {
	if f == nil {
		return admin.PackText{}
	}
	t := admin.PackText{Present: true}
	if cat == nil {
		return t
	}
	rep := cat.CheckPack(f)
	t.Available, t.Percent, t.Outdated = rep.Available(), rep.Percent(), len(rep.Outdated)
	t.Used = len(rep.Texts) > 0
	return t
}

// signerLabel names a signer key: "" stays "", the built-in key is
// "First-party key", a key from the environment is "Custom signer <id>", and
// an id that is no longer trusted shows as the bare id.
func (p *packageAdmin) signerLabel(id string) string {
	if id == "" {
		return ""
	}
	if pub, err := packages.ParsePublicKey(config.FirstPartyKey); err == nil && packages.KeyID(pub) == id {
		return "First-party key"
	}
	if _, ok := p.mgr().Trust[id]; ok {
		return "Custom signer " + id
	}
	return id
}

// InspectLanguagePack reads an uploaded pack and says what installing it would do.
func (p *packageAdmin) InspectLanguagePack(ctx context.Context, data []byte) (admin.LanguagePackSummary, error) {
	pkg, err := packages.ParseNew(data, packages.DefaultLimits)
	if err != nil {
		return admin.LanguagePackSummary{}, packRefusal(err)
	}
	if pkg.Kind != packages.KindLanguagePack {
		return admin.LanguagePackSummary{}, notAPack(pkg.Kind)
	}
	lp, err := pkg.LanguagePack()
	if err != nil {
		return admin.LanguagePackSummary{}, packRefusal(err)
	}
	sum := admin.LanguagePackSummary{Name: pkg.Name, Tag: lp.Tag, Version: pkg.Version, Public: packText(i18n.Public(), lp.Public)}
	if pkg.Signature != nil {
		sum.Signed, sum.Signer = true, p.signerLabel(pkg.Signature.Signer)
	}
	if _, _, policyErr := p.mgr().PolicyOrigin(ctx, pkg, packages.SourceUpload); policyErr != nil {
		// Only a refusal is the owner's to read; anything else (a store error) is logged and answers 500.
		var ref *admin.Refusal
		if !errors.As(refusal(policyErr), &ref) {
			return admin.LanguagePackSummary{}, policyErr
		}
		sum.Problem = policyErr.Error()
	}
	if sum.Problem != "" {
		// Install would refuse it anyway; the store is not read (a refused pack
		// needs no update or confirmation step).
		return sum, nil
	}
	if row, err := p.mgr().Store().Get(ctx, pkg.Kind, pkg.Name); err == nil {
		sum.Updating, sum.InstalledVersion = true, row.Version
		if row.State == packages.StateUninstalling && sum.Problem == "" {
			sum.Problem = packages.ErrUninstalling.Error()
		}
	} else if !errors.Is(err, packages.ErrNotFound) {
		return admin.LanguagePackSummary{}, err
	}
	need, err := p.mgr().NeedsConfirmation(ctx, pkg, packages.SourceUpload)
	if err != nil {
		return admin.LanguagePackSummary{}, err
	}
	if need != nil {
		sum.Confirm = &admin.ConfirmInfo{
			Name: need.Name, Downgrade: need.Downgrade, SignerChange: need.SignerChange,
			OldVersion: need.OldVersion, NewVersion: need.NewVersion,
			OldSigner: p.signerLabel(need.OldSigner), NewSigner: p.signerLabel(need.NewSigner),
		}
	}
	return sum, nil
}

// InstallLanguagePack installs an uploaded pack. Any other kind is refused
// here, before Manager.Install, so the language-pack opt-in never opens a
// plugin or theme install without its permission prompt.
func (p *packageAdmin) InstallLanguagePack(ctx context.Context, data []byte, confirm bool) error {
	pkg, err := packages.Parse(data, packages.DefaultLimits)
	if err != nil {
		return packRefusal(err)
	}
	if pkg.Kind != packages.KindLanguagePack {
		return notAPack(pkg.Kind)
	}
	_, err = p.mgr().Install(actorCtx(ctx), data, packages.InstallRequest{Source: packages.SourceUpload, Confirm: confirm, AllowLanguagePack: true})
	return packRefusal(err)
}

// RemoveLanguagePack removes the pack; the Manager writes the audit row.
func (p *packageAdmin) RemoveLanguagePack(ctx context.Context, name string) error {
	err := p.mgr().Uninstall(actorCtx(ctx), packages.KindLanguagePack, name, packages.UninstallOpts{})
	if errors.Is(err, packages.ErrNotFound) {
		return admin.ErrLanguagePackNotFound
	}
	return refusal(err)
}

// packRefusal keeps a *i18n.FormatError reachable (the admin builds the
// sentence); everything else goes through refusal.
func packRefusal(err error) error {
	var fe *i18n.FormatError
	if errors.As(err, &fe) {
		return err
	}
	return refusal(err)
}

func notAPack(k packages.Kind) error {
	return &admin.Refusal{Msg: fmt.Sprintf("This file is a %s, not a language pack. Install it from Settings > Plugins or Appearance > Themes.", k)}
}
