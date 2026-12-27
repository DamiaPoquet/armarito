package barcode

import (
	"fmt"
	"html"
	"strings"

	"github.com/DamiaPoquet/armarito/internal/domain"
)

// Pure-Go Code128B encoding table (ISO/IEC 15417). Each pattern is 6 alternating
// bar/space module widths summing to 11 modules; STOP (106) has 7 modules summing to 13.
var code128Patterns = [107]string{
	"212222", "222122", "222221", "121223", "121322", "131222", "122213", "122312", "132212", "221213",
	"221312", "231212", "112232", "122132", "122231", "113222", "123122", "123221", "223211", "221132",
	"221231", "213212", "223112", "312131", "311222", "321122", "321221", "312212", "322112", "322211",
	"212123", "212321", "232121", "111323", "131123", "131321", "112313", "132113", "132311", "211313",
	"231113", "231311", "112133", "112331", "132131", "113123", "113321", "133121", "313121", "211331",
	"231131", "213113", "213311", "213131", "311123", "311321", "331121", "312113", "312311", "332111",
	"314111", "221411", "431111", "111224", "111422", "121124", "121421", "141122", "141221", "112214",
	"112412", "122114", "122411", "142112", "142211", "241211", "221114", "413111", "241112", "134111",
	"111242", "121142", "121241", "114212", "124112", "124211", "411212", "421112", "421211", "212141",
	"214121", "412121", "111143", "111341", "131141", "114113", "114311", "411113", "411311", "113141",
	"114131", "311141", "411131", "211412", "211214", "211232", "2331112",
}

// RenderCode128SVG draws a scannable Code128 barcode label as an SVG image with a readable caption.
func RenderCode128SVG(data, label string) (string, error) {
	if len(data) == 0 || len(data) > 80 {
		return "", domain.InvalidInput("barcode data length must be between 1 and 80 ASCII characters")
	}

	codes := make([]int, 0, len(data)+3)
	codes = append(codes, 104) // Start Code B
	checksum := 104
	for i := 0; i < len(data); i++ {
		b := data[i]
		if b < 32 || b > 126 {
			return "", domain.InvalidInput("barcode data must contain printable ASCII characters")
		}
		val := int(b - 32)
		codes = append(codes, val)
		checksum += val * (i + 1)
	}
	codes = append(codes, checksum%103)
	codes = append(codes, 106) // Stop

	const (
		moduleW   = 2
		quietMods = 10
		barHeight = 56
		topPad    = 10
		bottomPad = 24
	)

	totalModules := quietMods * 2
	for _, c := range codes {
		pat := code128Patterns[c]
		for j := 0; j < len(pat); j++ {
			totalModules += int(pat[j] - '0')
		}
	}
	width := totalModules * moduleW
	height := topPad + barHeight + bottomPad

	var sb strings.Builder
	fmt.Fprintf(&sb, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="%s">`,
		width, height, width, height, html.EscapeString(data))
	fmt.Fprintf(&sb, `<rect width="%d" height="%d" fill="#ffffff"/>`, width, height)
	sb.WriteString(`<g fill="#111111">`)

	x := quietMods * moduleW
	for _, c := range codes {
		pat := code128Patterns[c]
		for j := 0; j < len(pat); j++ {
			w := int(pat[j]-'0') * moduleW
			if j%2 == 0 {
				fmt.Fprintf(&sb, `<rect x="%d" y="%d" width="%d" height="%d"/>`, x, topPad, w, barHeight)
			}
			x += w
		}
	}
	sb.WriteString(`</g>`)

	caption := data
	if strings.TrimSpace(label) != "" {
		caption = label + " · " + data
	}
	fmt.Fprintf(&sb, `<text x="%d" y="%d" text-anchor="middle" font-family="ui-monospace, SFMono-Regular, Menlo, monospace" font-size="11" fill="#111111">%s</text>`,
		width/2, topPad+barHeight+16, html.EscapeString(caption))
	sb.WriteString(`</svg>`)
	return sb.String(), nil
}
