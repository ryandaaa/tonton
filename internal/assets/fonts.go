package assets

import (
	"embed"
	"github.com/egoist/mygo/ui"
)

//go:embed fonts/Onest-*.ttf
var fonts embed.FS

func RegisterFonts() {
	for n, f := range map[string]string{"Onest": "Onest-Regular", "Bold": "Onest-Bold"} {
		b, _ := fonts.ReadFile("fonts/" + f + ".ttf")
		if err := ui.RegisterFont(b, n); err != nil {
			panic(err)
		}
	}
}
