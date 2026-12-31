// Package uitheme 定义本程序的双主题配色与圆角尺寸。
//
// 默认主题是 Fyne 自带的蓝紫系，与本程序想要的中性观感相去甚远，因此在这里
// 覆写颜色与圆角，其余（字体、图标、文字尺寸）仍交给自带主题，避免牵动布局。
//
// 配色规则：
//   - 浅色：页面 #F7F8FA、卡片 #FFFFFF、正文 #242833、次要 #626875、强调 #1A87B0；
//   - 深色：中性深灰，不用纯黑；强调色提亮一档，保证在深灰上仍然读得清；
//   - 不引入紫色与高饱和色，强调色只用于主按钮、链接与焦点。
package uitheme

import (
	"image/color"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/theme"
)

// Theme 是在自带主题之上只覆写颜色与圆角的主题。
type Theme struct {
	base fyne.Theme
}

// New 返回本程序使用的主题。
// 不缓存实例即可：Fyne 只在主题变更时重建资源，重复调用不会造成每帧开销。
func New() fyne.Theme {
	return &Theme{base: theme.DefaultTheme()}
}

// Color 按变体取调色板；调色板没有的名字回落到自带主题，
// 免得以后 Fyne 新增颜色时这里漏掉一个就变成透明。
func (t *Theme) Color(name fyne.ThemeColorName, variant fyne.ThemeVariant) color.Color {
	palette := light
	if variant == theme.VariantDark {
		palette = dark
	}
	if c, ok := palette[name]; ok {
		return c
	}
	return t.base.Color(name, variant)
}

// Font 沿用自带主题的字体。
func (t *Theme) Font(style fyne.TextStyle) fyne.Resource {
	return t.base.Font(style)
}

// Icon 沿用自带主题的图标。
func (t *Theme) Icon(name fyne.ThemeIconName) fyne.Resource {
	return t.base.Icon(name)
}

// Size 只覆写圆角与分隔线粗细。
// 内边距、文字尺寸等一律沿用自带值：它们牵动每一处布局，改了就得全盘重调。
func (t *Theme) Size(name fyne.ThemeSizeName) float32 {
	if s, ok := sizes[name]; ok {
		return s
	}
	return t.base.Size(name)
}

// hex 把 0xRRGGBB 转成不透明颜色，便于按设计稿的色值直接书写。
func hex(v uint32) color.Color {
	return color.NRGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xFF}
}

// alpha 在给定颜色上叠加透明度。
func alpha(c color.Color, a uint8) color.Color {
	r, g, b, _ := c.RGBA()
	return color.NRGBA{R: uint8(r >> 8), G: uint8(g >> 8), B: uint8(b >> 8), A: a}
}

var (
	lightPrimary = hex(0x1A87B0)
	darkPrimary  = hex(0x4FB3D4)
)

// light 是浅色调色板。
var light = map[fyne.ThemeColorName]color.Color{
	theme.ColorNameBackground:  hex(0xF7F8FA),
	theme.ColorNameForeground:  hex(0x242833),
	theme.ColorNamePlaceHolder: hex(0x626875),

	theme.ColorNamePrimary:             lightPrimary,
	theme.ColorNameHyperlink:           lightPrimary,
	theme.ColorNameForegroundOnPrimary: color.White,
	theme.ColorNameFocus:               lightPrimary,
	theme.ColorNameSelection:           alpha(lightPrimary, 0x33),

	theme.ColorNameButton:         hex(0xE9ECF1), // 次要按钮：灰底黑字
	theme.ColorNameDisabledButton: hex(0xF1F3F6),
	theme.ColorNameDisabled:       hex(0xB4BAC6),
	theme.ColorNameHover:          hex(0xE3E7EE),
	theme.ColorNamePressed:        hex(0xD8DEE8),

	theme.ColorNameInputBackground:  hex(0xFFFFFF), // 卡片与输入框底
	theme.ColorNameInputBorder:      hex(0xDCE1E9),
	theme.ColorNameMenuBackground:   hex(0xFFFFFF),
	theme.ColorNameHeaderBackground: hex(0xFFFFFF),

	theme.ColorNameSeparator:           hex(0xE5E8EE),
	theme.ColorNameShadow:              alpha(hex(0x242833), 0x22),
	theme.ColorNameOverlayBackground:   alpha(hex(0x242833), 0x55),
	theme.ColorNameScrollBar:           hex(0xC7CDD8),
	theme.ColorNameScrollBarBackground: color.NRGBA{},

	theme.ColorNameError:               hex(0xC2453D),
	theme.ColorNameForegroundOnError:   color.White,
	theme.ColorNameWarning:             hex(0xB7791F),
	theme.ColorNameForegroundOnWarning: color.White,
	theme.ColorNameSuccess:             hex(0x2E7D5B),
	theme.ColorNameForegroundOnSuccess: color.White,

	theme.ColorNameInnerWindowBorder:         hex(0xE5E8EE),
	theme.ColorNameInnerWindowBorderInactive: hex(0xEFF1F4),
}

// dark 是深色调色板：中性深灰，不用纯黑。
var dark = map[fyne.ThemeColorName]color.Color{
	theme.ColorNameBackground:  hex(0x1C1F24),
	theme.ColorNameForeground:  hex(0xE6E9EF),
	theme.ColorNamePlaceHolder: hex(0x98A2B3),

	theme.ColorNamePrimary:             darkPrimary,
	theme.ColorNameHyperlink:           darkPrimary,
	theme.ColorNameForegroundOnPrimary: hex(0x0F1418),
	theme.ColorNameFocus:               darkPrimary,
	theme.ColorNameSelection:           alpha(darkPrimary, 0x44),

	theme.ColorNameButton:         hex(0x2A2F37),
	theme.ColorNameDisabledButton: hex(0x23272E),
	theme.ColorNameDisabled:       hex(0x6B7480),
	theme.ColorNameHover:          hex(0x343A44),
	theme.ColorNamePressed:        hex(0x3E4652),

	theme.ColorNameInputBackground:  hex(0x242A32),
	theme.ColorNameInputBorder:      hex(0x333A45),
	theme.ColorNameMenuBackground:   hex(0x242A32),
	theme.ColorNameHeaderBackground: hex(0x1F242B),

	theme.ColorNameSeparator:           hex(0x2F353E),
	theme.ColorNameShadow:              alpha(hex(0x000000), 0x55),
	theme.ColorNameOverlayBackground:   alpha(hex(0x000000), 0x66),
	theme.ColorNameScrollBar:           hex(0x4A525E),
	theme.ColorNameScrollBarBackground: color.NRGBA{},

	theme.ColorNameError:               hex(0xD9695F),
	theme.ColorNameForegroundOnError:   color.White,
	theme.ColorNameWarning:             hex(0xD9A441),
	theme.ColorNameForegroundOnWarning: hex(0x1C1F24),
	theme.ColorNameSuccess:             hex(0x4FBF8B),
	theme.ColorNameForegroundOnSuccess: hex(0x0F1418),

	theme.ColorNameInnerWindowBorder:         hex(0x2F353E),
	theme.ColorNameInnerWindowBorderInactive: hex(0x262B33),
}

// sizes 只覆写圆角与分隔线：这两项不牵动布局，改起来安全。
var sizes = map[fyne.ThemeSizeName]float32{
	theme.SizeNameCardRadius:         12,
	theme.SizeNameInputRadius:        10,
	theme.SizeNameButtonRadius:       10,
	theme.SizeNameDialogRadius:       14,
	theme.SizeNamePopupRadius:        12,
	theme.SizeNameMenuRadius:         10,
	theme.SizeNameSelectionRadius:    6,
	theme.SizeNameSeparatorThickness: 1,
}
