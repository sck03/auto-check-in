package browser

import (
	"context"
	"encoding/json"

	"github.com/chromedp/chromedp"
)

// Native polling is useful for integration fixture setup. Production page
// operations use operation-scoped Go polling so cancellation leaves no JS timer.
func cdpPoll(expr string, out any, opts ...chromedp.PollOption) cdpActionFunc {
	return func(ctx context.Context) error {
		if out == nil {
			return chromedp.Do(ctx, chromedp.Poll[chromedp.Void](expr, opts...))
		}
		value, err := chromedp.Run(ctx, chromedp.Poll[[]byte](expr, opts...))
		if err != nil {
			return err
		}
		return json.Unmarshal(value, out)
	}
}
