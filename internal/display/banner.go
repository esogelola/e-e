package display

import "fmt"

const asciiArt = `
 ███████╗ ██████╗██╗  ██╗ ██████╗     ███████╗ ██████╗██╗  ██╗ ██████╗
 ██╔════╝██╔════╝██║  ██║██╔═══██╗    ██╔════╝██╔════╝██║  ██║██╔═══██╗
 █████╗  ██║     ███████║██║   ██║    █████╗  ██║     ███████║██║   ██║
 ██╔══╝  ██║     ██╔══██║██║   ██║    ██╔══╝  ██║     ██╔══██║██║   ██║
 ███████╗╚██████╗██║  ██║╚██████╔╝    ███████╗╚██████╗██║  ██║╚██████╔╝
 ╚══════╝ ╚═════╝╚═╝  ╚═╝ ╚═════╝     ╚══════╝ ╚═════╝╚═╝  ╚═╝ ╚═════╝`

func PrintBanner(version string) {
	art := TitleStyle.Render(asciiArt)
	tagline := MutedStyle.Render("  your friendly neighborhood arbitrage agent")
	ver := MutedStyle.Render(fmt.Sprintf("  v%s — observe mode", version))

	content := fmt.Sprintf("%s\n\n%s\n%s", art, tagline, ver)
	box := BoxStyle.Render(content)
	fmt.Println(box)
}
