package wpimport

import (
	"regexp"
	"testing"
)

// TestLazyRegexpsCompile forces every lazily compiled pattern, so a bad one
// still fails the test run instead of the first import.
func TestLazyRegexpsCompile(t *testing.T) {
	lazy := map[string]func() *regexp.Regexp{
		"acfDateRe": acfDateRe, "acfEmailRe": acfEmailRe, "acfKeyRe": acfKeyRe, "acfNumberRe": acfNumberRe, "acfRowKeyRe": acfRowKeyRe,
		"attrPairRe": attrPairRe, "blankLinesRe": blankLinesRe, "blockStart": blockStart,
		"canonicalRe": canonicalRe, "captionImg": captionImg, "captionRe": captionRe,
		"commentRe": commentRe, "classAttrRe": classAttrRe, "colorTokenRe": colorTokenRe, "cssLengthRe": cssLengthRe, "designHexRe": designHexRe, "imgTagRe": imgTagRe, "secondaryIDRe": secondaryIDRe, "templateHdrRe": templateHdrRe, "themePathRe": themePathRe, "varCallRe": varCallRe, "presetPipeRe": presetPipeRe, "presetVarRe": presetVarRe, "embedSCRe": embedSCRe, "linkTagRe": linkTagRe,
		"metaContentRE": metaContentRE, "metaTagRe": metaTagRe, "shortcodeRe": shortcodeRe,
		"tagRe": tagRe, "titleRe": titleRe, "twitterURLRE": twitterURLRE,
		"cf7CCRe": cf7CCRe, "cf7MailTagRe": cf7MailTagRe, "cf7ReplyToRe": cf7ReplyToRe,
		"gfFieldTagRe": gfFieldTagRe, "gfMergeTagRe": gfMergeTagRe, "idAttrRe": idAttrRe, "manyNewlinesRe": manyNewlinesRe,
		"ninjaTokenRe": ninjaTokenRe, "numericIDRe": numericIDRe, "shortcodeIDRe": shortcodeIDRe, "vcNextKeyRe": vcNextKeyRe,
		"wpfFieldTagRe": wpfFieldTagRe, "wrapperIDRe": wrapperIDRe,
		"vcKeyRe": vcKeyRe, "vcIframeSrcRe": vcIframeSrcRe, "vcRawPairRe": vcRawPairRe, "vcTagRe": vcTagRe, "vimeoRe": vimeoRe, "youtubeRe": youtubeRe,
		"gtmLoaderRe": gtmLoaderRe, "gtmSnippetRe": gtmSnippetRe, "gtagLoaderRe": gtagLoaderRe, "gtagConfigRe": gtagConfigRe,
		"apDoubleBrRe": apDoubleBrRe, "apBlockOpenRe": apBlockOpenRe, "apBlockCloseRe": apBlockCloseRe, "apHrRe": apHrRe, "apOptionRe": apOptionRe, "apOptionEndRe": apOptionEndRe, "apObjectOpenRe": apObjectOpenRe, "apObjectEndRe": apObjectEndRe, "apParamRe": apParamRe, "apMediaOpenRe": apMediaOpenRe, "apMediaEndRe": apMediaEndRe, "apSourceRe": apSourceRe, "apFigcapRe": apFigcapRe, "apFigcapEndRe": apFigcapEndRe, "apManyNLRe": apManyNLRe, "apSplitRe": apSplitRe, "apEmptyPRe": apEmptyPRe, "apPTextEndRe": apPTextEndRe, "apPBlockPRe": apPBlockPRe, "apPLiRe": apPLiRe, "apPQuoteRe": apPQuoteRe, "apPOpenRe": apPOpenRe, "apPCloseRe": apPCloseRe, "apBrTagRe": apBrTagRe, "apLineEndRe": apLineEndRe, "apBrAfterRe": apBrAfterRe, "apBrBeforeRe": apBrBeforeRe, "apLastPRe": apLastPRe, "txMulRe": txMulRe,
	}
	for name, get := range lazy {
		if get() == nil {
			t.Errorf("%s compiled to nil", name)
		}
	}
	for plugin, spec := range seoSpecs {
		for _, get := range []func() *regexp.Regexp{spec.typeTitle, spec.typeDesc, spec.taxTitle, spec.typeNoindex, spec.taxNoindex} {
			if get != nil && get() == nil {
				t.Errorf("%s: spec pattern compiled to nil", plugin)
			}
		}
	}
}
