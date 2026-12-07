package logs

import (
	"errors"
	"net/url"
	"strconv"
	"strings"
)

// WithoutURL is err's text with the address it was asking cut down to
// its scheme and host. A subscription's address holds its token, and Go's
// network errors quote the whole of it:
//
//	Get "https://example.com/sub?token=…": dial tcp: i/o timeout
//
// becomes
//
//	Get "https://example.com/…": dial tcp: i/o timeout
func WithoutURL(err error) string {
	if err == nil {
		return ""
	}
	text := err.Error()
	var ue *url.Error
	if !errors.As(err, &ue) || ue.URL == "" {
		return text
	}
	short := "…"
	if u, perr := url.Parse(ue.URL); perr == nil && u.Host != "" {
		short = u.Scheme + "://" + u.Host + "/…"
	}
	// The error quotes the address; one with characters a quote escapes
	// reads differently there than bare.
	text = strings.ReplaceAll(text, strconv.Quote(ue.URL), strconv.Quote(short))
	return strings.ReplaceAll(text, ue.URL, short)
}
