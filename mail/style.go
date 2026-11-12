package mail

import (
	"context"

	"github.com/laravel/go-framework/config"
	"github.com/laravel/go-framework/internal/viewrequest"
)

// A ButtonStyle changes how [Button] looks.
type ButtonStyle struct {
	// Secondary makes the button white with a border, in place of black.
	Secondary bool
	// Align is left, the default, center, or right.
	Align string
}

func buttonStyle(styles []ButtonStyle) ButtonStyle {
	s := ButtonStyle{Align: "left"}
	if len(styles) > 0 {
		s.Secondary = styles[0].Secondary
		if styles[0].Align != "" {
			s.Align = styles[0].Align
		}
	}

	return s
}

func (s ButtonStyle) color() string {
	if s.Secondary {
		return "secondary"
	}

	return "primary"
}

func (s ButtonStyle) background() string {
	if s.Secondary {
		return "#ffffff"
	}

	return "#09090b"
}

// tableStyle sets the margins that align the button, since a margin of 0
// on either side would override the table's align attribute in browsers.
func (s ButtonStyle) tableStyle() string {
	switch s.Align {
	case "center":
		return "margin: 8px auto 24px;"
	case "right":
		return "margin: 8px 0 24px auto;"
	}

	return "margin: 8px 0 24px;"
}

func (s ButtonStyle) cellStyle() string {
	style := "border-radius: 6px; background-color: " + s.background() + ";"
	if s.Secondary {
		style += " border: 1px solid #e4e4e7;"
	}

	return style
}

func (s ButtonStyle) linkStyle() string {
	text := "#ffffff"
	if s.Secondary {
		text = "#09090b"
	}

	return "display: inline-block; padding: 12px 20px; border-radius: 6px; color: " + text + "; font-size: 14px; font-weight: 600; line-height: 1; text-decoration: none;"
}

// appConfig returns the configuration a mail view renders with.
func appConfig(ctx context.Context) *config.Config {
	if app, ok := viewrequest.From(ctx).(interface{ Config() *config.Config }); ok {
		return app.Config()
	}

	return config.Default()
}

const layoutStyle = `<style>
body { margin: 0; padding: 0; background-color: #ffffff; }
.content h1 { margin: 0 0 24px; color: #09090b; font-size: 24px; font-weight: 600; line-height: 1.3; letter-spacing: -0.02em; }
.content h2 { margin: 32px 0 16px; color: #09090b; font-size: 20px; font-weight: 600; line-height: 1.3; letter-spacing: -0.01em; }
.content h3 { margin: 24px 0 12px; color: #09090b; font-size: 16px; font-weight: 600; line-height: 1.4; }
.content p { margin: 0 0 16px; }
.content a { color: #09090b; text-decoration: underline; }
.fine-print a { color: #71717b; text-decoration: underline; }
.content strong, .content b { color: #09090b; font-weight: 600; }
.content ul, .content ol { margin: 0 0 16px; padding-left: 24px; }
.content li { margin: 0 0 4px; }
.content code { background-color: #f4f4f5; border-radius: 4px; padding: 2px 4px; font-size: 14px; }
.content .table table { width: 100%; border-collapse: collapse; margin: 0 0 16px; }
.content .table th { border-bottom: 1px solid #e4e4e7; padding: 8px 12px 8px 0; color: #71717b; font-size: 14px; font-weight: 500; text-align: left; }
.content .table td { border-bottom: 1px solid #e4e4e7; padding: 10px 12px 10px 0; color: #18181b; text-align: left; }
@media only screen and (max-width: 600px) {
.inner { width: 100% !important; }
.inner-cell { padding: 32px 20px !important; }
}
</style>`
