package pluginhost

import (
	"context"

	"hatamoto.dev/sdk"
)

// mediaAccessSDK is the lowest SDK a provider must admit to be asked about media.
const mediaAccessSDK = "0.32.0"

// GrantedMedia is Granted for a gated media item: the value carries Media{ID}
// and an empty Entity. A provider whose sdk range does not admit 0.32.0 is not
// asked: false, like every other doubt.
func (c *AccessChecker) GrantedMedia(ctx context.Context, cookies map[string]string, mediaID string, req sdk.AccessRequirement) bool {
	if mediaID == "" {
		return false
	}
	return c.ask(ctx, cookies, req,
		func(prov AccessProviderInfo) bool {
			ok, err := sdk.Satisfies(mediaAccessSDK, prov.SDK)
			return err == nil && ok
		},
		func(send map[string]string) sdk.AccessCheckValue {
			return sdk.AccessCheckValue{Cookies: send, Media: &sdk.MediaRef{ID: mediaID}, Required: req}
		})
}
