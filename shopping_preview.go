package main

import (
	"context"
	_ "embed"
)

//go:embed shopping/preview_fields.js
var previewFieldsJS string

//go:embed shopping/preview.js
var previewJS string

//go:embed shopping/cart_controls.js
var cartControlsJS string

const clearControlMarkers = `for(const el of nodes) if(el.hasAttribute('data-eleme-ref')){
	el.removeAttribute('data-eleme-ref'); el.removeAttribute('data-eleme-cart-label');
}`

// A narrow observation still uses the same official origin, page-kind
// check, transient DOM markers and protected ClickRef as the full reader.
func (s *shopping) cartControls(ctx context.Context, args observeArgs) (*PageView, error) {
	if args.ElementOffset < 0 || args.ElementOffset >= maxElementNumber {
		return nil, shoppingError("invalid_offset")
	}
	limit := args.MaxElements
	if limit <= 0 {
		limit = 120
	}
	window := "const start=" + literal(args.ElementOffset) + ",limit=" + literal(min(limit, 1000, maxElementNumber-args.ElementOffset)) + ";"
	var data struct {
		Challenge bool
		Name      string
		Items     []ElementRef
		More      bool
	}
	// Clear prior markers in the same DOM read even when there is no match.
	page, err := s.observePage(ctx, true, section{clearControlMarkers + window + previewFieldsJS + cartBoundaryJS + cartControlsJS, &data})
	if err != nil {
		return nil, err
	}
	if page.Kind == "login" || data.Challenge {
		s.forget()
		return nil, shoppingError("human_confirmation_required")
	}
	if page.Control == "user" {
		return nil, shoppingError("user_active")
	}
	v := &PageView{Scope: "cart", PageKind: page.Kind, PageLabel: "店铺购物车", Text: data.Name, Interactive: data.Items}
	if args.MaxTextChars > 0 {
		v.Text = truncateRunes(v.Text, args.MaxTextChars)
	}
	if data.More {
		v.NextElementOffset = args.ElementOffset + len(v.Interactive)
	}
	if len(v.Interactive) == 0 {
		v.Notice = "未找到可确认的购物车控件。请核对页面状态，不要猜测或重试。"
	}
	return v, nil
}

// H5 often renders labels without a usable account/shop/SKU binding.
// Keep those labels out of the verified snapshot, quote and action paths.
// Only the passive browse tools request this optional projection.
type shopPreview struct {
	Challenge bool
	Name      string
	Channel   string
	Regions   map[string]string
	Cart      cartView
	Menu      catalog
	Rules     []offer
}

type browseRequest struct {
	menu   *catalog
	deals  *offerPanelView
	addons *addonArgs // if set, read only the open add-on panel into menu
}

func (s *shopping) browse(ctx context.Context, req browseRequest) (*shoppingPage, error) {
	var preview *shopPreview
	var parts []section
	var window any
	if q := req.addons; q != nil {
		parts = append(parts, section{menuJS + "return readMenu(addons);", req.menu})
		// Only bounded literal filters go into this read, never a cursor,
		// shop ref, selector or user-provided executable expression.
		window = map[string]any{"query": q.Query, "category": q.Category, "offset": q.Offset, "size": q.Size}
	} else if req.menu != nil {
		parts = append(parts, menuSection(req.menu))
	}
	if req.deals != nil {
		parts = append(parts, section{offersJS, req.deals})
	}
	flags := map[string]any{"wantMenu": req.menu != nil, "wantDeals": req.deals != nil, "addonWindow": window}
	parts = append(parts, section{previewFieldsJS + previewJS + "return readPreview(" + literal(flags) + ");", &preview})
	p, err := s.observe(ctx, parts...)
	if err == nil && preview != nil && preview.Challenge {
		s.forget()
		return nil, shoppingError("human_confirmation_required")
	}
	if err != nil || p.Kind != "restaurant" || preview == nil || preview.Name == "" || p.Shop.Ref != "" || p.bound {
		return p, err
	}
	if req.menu != nil {
		*req.menu = preview.Menu
	}
	if req.deals != nil {
		*req.deals = offerPanelView{Partial: true, Rules: preview.Rules}
	}
	return &shoppingPage{
		tab: p.tab, document: p.document, recipient: p.recipient, mouseSequence: p.mouseSequence,
		ReadOnly: true, Source: p.Source, Kind: p.Kind, Captured: p.Captured, Control: p.Control,
		LoginRequired: p.LoginRequired, Shop: shopView{Name: preview.Name}, Channel: preview.Channel,
		Regions: preview.Regions, Cart: preview.Cart,
	}, nil
}
