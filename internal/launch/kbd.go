package launch

import (
	"fmt"
	"strconv"
	"strings"

	"pam-desktop-manager/internal/i18n"
	"pam-desktop-manager/internal/store"
)

// KeyboardLayout is a Windows keyboard layout (KLID) that can be announced to
// the RDP server: the remote session uses it when it is installed there.
type KeyboardLayout struct {
	ID   uint32 `json:"id"`
	Name string `json:"name"`
}

// KeyboardLayouts returns the layouts offered in the settings (names in the
// current language).
func KeyboardLayouts() []KeyboardLayout {
	return []KeyboardLayout{
		{0x0000040C, i18n.T("Français (France)")},
		{0x0000080C, i18n.T("Français (Belgique)")},
		{0x0000100C, i18n.T("Français (Suisse)")},
		{0x00001009, i18n.T("Français (Canada)")},
		{0x00011009, i18n.T("Français (Canada, CSA)")},
		{0x00000409, i18n.T("Anglais (États-Unis)")},
		{0x00020409, i18n.T("Anglais (États-Unis, international)")},
		{0x00000809, i18n.T("Anglais (Royaume-Uni)")},
		{0x00000407, i18n.T("Allemand (Allemagne)")},
		{0x00000807, i18n.T("Allemand (Suisse)")},
		{0x0000040A, i18n.T("Espagnol (Espagne)")},
		{0x0000080A, i18n.T("Espagnol (Amérique latine)")},
		{0x00000410, i18n.T("Italien")},
		{0x00000816, i18n.T("Portugais (Portugal)")},
		{0x00000416, i18n.T("Portugais (Brésil)")},
		{0x00000413, i18n.T("Néerlandais")},
		{0x00000813, i18n.T("Néerlandais (Belgique)")},
		{0x0000041D, i18n.T("Suédois")},
		{0x00000414, i18n.T("Norvégien")},
		{0x00000406, i18n.T("Danois")},
		{0x0000040B, i18n.T("Finnois")},
		{0x00000415, i18n.T("Polonais (programmeurs)")},
	}
}

// ParseKeyboardLayout reads "0x0000040C" / "0000040C" ("" = none).
func ParseKeyboardLayout(s string) uint32 {
	s = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "0x")
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0
	}
	return uint32(v)
}

// AnnouncedKeyboardLayout is the layout sent to the server: the configured
// one, the local one when automatic, none when disabled or unknown.
func AnnouncedKeyboardLayout(s store.Settings) uint32 {
	switch s.RDPKeyboardLayout {
	case "":
		return DetectKeyboardLayout()
	case "none":
		return 0
	}
	return ParseKeyboardLayout(s.RDPKeyboardLayout)
}

// KeyboardArg is the FreeRDP keyboard option: the announced layout (0 =
// none) and, for the embedded engine, Unicode input. FreeRDP disables Unicode
// keyboard events unless requested: without it the capability is not
// negotiated and every character of the "unicode" mode (and "Taper le
// presse-papiers") is silently dropped. It changes nothing for physical keys.
func KeyboardArg(layout uint32, unicode bool) string {
	var opts []string
	if layout != 0 {
		opts = append(opts, fmt.Sprintf("layout:0x%08X", layout))
	}
	if unicode {
		opts = append(opts, "unicode:on")
	}
	if len(opts) == 0 {
		return ""
	}
	return "/kbd:" + strings.Join(opts, ",")
}

// macLayouts maps macOS input sources (com.apple.keylayout.<name>) to KLIDs.
var macLayouts = map[string]uint32{
	"french": 0x040C, "french-pc": 0x040C, "french-numerical": 0x040C,
	"belgian": 0x080C, "swissfrench": 0x100C, "canadian-csa": 0x11009, "canadianfrench-pc": 0x1009,
	"us": 0x0409, "abc": 0x0409, "usextended": 0x0409, "usinternational-pc": 0x20409,
	"british": 0x0809, "british-pc": 0x0809, "irish": 0x1809,
	"german": 0x0407, "austrian": 0x0407, "swissgerman": 0x0807,
	"spanish": 0x040A, "spanish-iso": 0x040A, "latinamerican": 0x080A,
	"italian": 0x0410, "italian-pro": 0x0410,
	"portuguese": 0x0816, "brazilian": 0x0416, "brazilian-abnt2": 0x0416,
	"dutch": 0x0413, "swedish": 0x041D, "swedish-pro": 0x041D,
	"norwegian": 0x0414, "danish": 0x0406, "finnish": 0x040B,
	"polish": 0x0415, "polishpro": 0x0415,
}

// xkbLayouts maps X keyboard layouts (setxkbmap) to KLIDs.
var xkbLayouts = map[string]uint32{
	"fr": 0x040C, "be": 0x080C, "ca": 0x1009, "us": 0x0409, "gb": 0x0809, "ie": 0x1809,
	"de": 0x0407, "at": 0x0407, "ch": 0x0807, "es": 0x040A, "latam": 0x080A, "it": 0x0410,
	"pt": 0x0816, "br": 0x0416, "nl": 0x0413, "se": 0x041D, "no": 0x0414, "dk": 0x0406,
	"fi": 0x040B, "pl": 0x0415,
}
