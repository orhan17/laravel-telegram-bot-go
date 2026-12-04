package telegrambot

import (
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"net/http"

	"go.laravel.com/web"
)

// verifySecret lets through only the requests that carry the bot's secret
// token, before the body is read. It compares digests, so the comparison
// takes the same time whatever the header holds, its length included.
type verifySecret struct {
	tg *Telegram
}

func (v verifySecret) Handle(r *web.Request, next web.Next) *web.Response {
	bot, ok := v.tg.bots[r.PathValue("bot")]
	if !ok {
		return web.Fail(&web.Error{Status: http.StatusNotFound})
	}

	got := sha256.Sum256([]byte(r.Header.Get(SecretHeader)))
	want := sha256.Sum256([]byte(bot.cfg.WebhookSecret))
	if subtle.ConstantTimeCompare(got[:], want[:]) != 1 {
		return web.Fail(&web.Error{Status: http.StatusForbidden})
	}

	return next(r)
}

// webhook answers Telegram's request with 200 OK once the update is
// handled. Telegram retries anything else, so an update that doesn't
// decode, or a handler that fails, is reported instead.
func (t *Telegram) webhook(r *web.Request) *web.Response {
	bot := t.bots[r.PathValue("bot")]

	body, err := io.ReadAll(r.Body)
	if err == nil {
		var update *Update
		if update, err = ParseUpdate(body); err == nil {
			bot.HandleUpdate(r, update)
		}
	}
	if err != nil {
		r.Report(err)
	}

	return web.Text("")
}
