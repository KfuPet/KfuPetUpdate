package uifx

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"
)

// cardPadding 是卡片内容到边框的距离。
const cardPadding = float32(20)

// compactCardPadding 是紧凑卡片的内边距。
const compactCardPadding = float32(14)

// Card 是一张带圆角、内边距与细描边的面板。
//
// 页面内容直接铺在背景上时，标题、正文与按钮处在同一平面上，越往下加内容越分不清主次；
// 把一组相关内容收进卡片后，背景与卡片之间有了层次，内边距也顺手统一了。
type Card struct {
	widget.BaseWidget

	content  fyne.CanvasObject
	padding  float32
	minWidth float32
}

// NewCard 用默认内边距包一张卡片；宽度由内容决定。
func NewCard(content fyne.CanvasObject) *Card {
	c := &Card{content: content, padding: cardPadding}
	c.ExtendBaseWidget(c)
	return c
}

// NewCardWithWidth 包一张卡片，并保证它至少有 minWidth 宽。
// 内容较窄的页面（如向导第一步）用它撑出统一的版心，避免每页宽度来回跳。
func NewCardWithWidth(content fyne.CanvasObject, minWidth float32) *Card {
	c := NewCard(content)
	c.minWidth = minWidth
	return c
}

// NewCardCompact 用更小的内边距包一张卡片，供内容较高的页面使用。
// 进度页最多九条步骤清单，常规内边距在 650×470 的窗口里会顶到边缘。
func NewCardCompact(content fyne.CanvasObject) *Card {
	c := &Card{content: content, padding: compactCardPadding}
	c.ExtendBaseWidget(c)
	return c
}

// CreateRenderer 组装背景与内容。
func (c *Card) CreateRenderer() fyne.WidgetRenderer {
	r := &cardRenderer{card: c, bg: canvas.NewRectangle(nil)}
	r.applyTheme()
	return r
}

type cardRenderer struct {
	card *Card
	bg   *canvas.Rectangle
}

// Layout 把背景铺满、内容按内边距内缩。
// 每帧都会被调用，因此这里只摆位置，不重置任何状态。
func (r *cardRenderer) Layout(size fyne.Size) {
	r.bg.Resize(size)
	r.bg.Move(fyne.NewPos(0, 0))

	p := r.card.padding
	inner := fyne.NewSize(maxFloat(size.Width-2*p, 0), maxFloat(size.Height-2*p, 0))
	r.card.content.Resize(inner)
	r.card.content.Move(fyne.NewPos(p, p))
}

// MinSize 是内容尺寸加上四边内边距，并受最小宽度约束。
func (r *cardRenderer) MinSize() fyne.Size {
	s := r.card.content.MinSize()
	w := s.Width + 2*r.card.padding
	h := s.Height + 2*r.card.padding
	if w < r.card.minWidth {
		w = r.card.minWidth
	}
	return fyne.NewSize(w, h)
}

// Refresh 重新取当前主题色：切换明暗主题时卡片要跟着变。
func (r *cardRenderer) Refresh() {
	r.applyTheme()
	r.card.content.Refresh()
}

// Objects 返回背景与内容；背景在下，内容在上。
func (r *cardRenderer) Objects() []fyne.CanvasObject {
	return []fyne.CanvasObject{r.bg, r.card.content}
}

// Destroy 无需释放资源。
func (r *cardRenderer) Destroy() {}

// applyTheme 把背景色、描边色与圆角对齐到当前主题。
func (r *cardRenderer) applyTheme() {
	r.bg.FillColor = theme.Color(theme.ColorNameInputBackground)
	r.bg.StrokeColor = theme.Color(theme.ColorNameSeparator)
	r.bg.StrokeWidth = 1
	r.bg.CornerRadius = theme.Size(theme.SizeNameCardRadius)
	r.bg.Refresh()
}

// maxFloat 返回两者中较大的一个。
func maxFloat(a, b float32) float32 {
	if a > b {
		return a
	}
	return b
}
