package ui

import (
	"fmt"

	"github.com/charmbracelet/lipgloss"
)

const asciiLogo = `
███████╗██╗   ██╗███╗   ██╗ █████╗ ██████╗ ███████╗███████╗
██╔════╝╚██╗ ██╔╝████╗  ██║██╔══██╗██╔══██╗██╔════╝██╔════╝
███████╗ ╚████╔╝ ██╔██╗ ██║███████║██████╔╝███████╗█████╗
╚════██║  ╚██╔╝  ██║╚██╗██║██╔══██║██╔═══╝ ╚════██║██╔══╝
███████║   ██║   ██║ ╚████║██║  ██║██║     ███████║███████╗
╚══════╝   ╚═╝   ╚═╝  ╚═══╝╚═╝  ╚═╝╚═╝     ╚══════╝╚══════╝`

const tagline = "Terminal workspace. AI-enhanced. Open source."

var (
	logoStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#00D9FF")).
			Bold(true)

	taglineStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#888888")).
			Italic(true)

	welcomeNameStyle = lipgloss.NewStyle().
				Foreground(lipgloss.Color("#FFFFFF")).
				Bold(true)

	subtitleStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#666666"))

	dividerStyle = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#333333"))
)

// RenderWelcomeBanner returns the styled ASCII banner for first launch.
func RenderWelcomeBanner() string {
	logo := logoStyle.Render(asciiLogo)
	tag := taglineStyle.Render(tagline)
	return fmt.Sprintf("%s\n%s", logo, tag)
}

// RenderSessionHeader returns a compact header for normal launches.
func RenderSessionHeader(userName string) string {
	logo := logoStyle.Render(asciiLogo)
	greeting := welcomeNameStyle.Render(fmt.Sprintf("  Welcome back, %s.", userName))
	hint := subtitleStyle.Render("  Type `open my ai` to start the AI assistant  •  Ctrl+C stops a command  •  Ctrl+Q quits")
	divider := dividerStyle.Render("  " + repeatChar("─", 62))
	return fmt.Sprintf("%s\n%s\n%s\n%s\n", logo, greeting, hint, divider)
}

func repeatChar(ch string, n int) string {
	result := ""
	for i := 0; i < n; i++ {
		result += ch
	}
	return result
}
