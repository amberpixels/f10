package remote

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// DefaultLocalPort is the local listener's port when the setting names none.
const DefaultLocalPort = 7411

// LocalToken names the local listener's session in a caller's Hello.
const LocalToken = "dashboard"

// codeLife is how long a code stands between the command that printed it
// and the browser that spends it.
const codeLife = time.Minute

// A Local is what the daemon asks of the loopback listener the web client
// is served on for this machine's user: the port, the check in front of the
// API, and the one-time codes a browser signs in with. Its session token
// lives in memory alone, so it ends with the daemon and never reaches a
// file, and it never travels in a url: a code does, and works once.
type Local struct {
	Dir string           // the setting's and the saved tokens' dir
	App http.Handler     // the web client's files
	Now func() time.Time // time.Now by default

	mu     sync.Mutex
	secret string
	codes  map[string]time.Time // each unspent code and when it expires
	store  *Store
}

// Port is the port the setting names, else the default. The daemon binds a
// free one when it is taken.
func (l *Local) Port() int {
	if c, err := ReadConfig(l.Dir); err == nil && c.LocalPort > 0 {
		return c.LocalPort
	}

	return DefaultLocalPort
}

func random() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("no random bytes for the local listener: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// Code issues a code a browser exchanges once, within a minute, for the
// session token. The first one makes the token.
func (l *Local) Code() (string, error) {
	code, err := random()
	if err != nil {
		return "", err
	}

	l.mu.Lock()
	defer l.mu.Unlock()

	if l.secret == "" {
		raw, err := random()
		if err != nil {
			return "", err
		}

		l.secret = tokenPrefix + raw
	}

	now := l.now()

	// spent ones are deleted on use; the rest go once they are too old
	for c, until := range l.codes {
		if !now.Before(until) {
			delete(l.codes, c)
		}
	}

	if l.codes == nil {
		l.codes = map[string]time.Time{}
	}

	l.codes[code] = now.Add(codeLife)

	return code, nil
}

// Exchange spends code for the session token; false for a code never
// issued, spent already or older than a minute.
func (l *Local) Exchange(code string) (string, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()

	until, ok := l.codes[code]
	if !ok {
		return "", false
	}

	delete(l.codes, code)

	if !l.now().Before(until) {
		return "", false
	}

	return l.secret, true
}

// Handler serves the web client's files and, behind the token check, the
// API, to a request named for this listener's own port. The code exchange
// alone takes no token, since it is how a browser gets one.
func (l *Local) Handler(api http.Handler, port int) http.Handler {
	checked := authWith(l.verify, api)

	calls := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if loopbackOnly[r.URL.Path] {
			api.ServeHTTP(w, r)

			return
		}

		checked.ServeHTTP(w, r)
	})

	return LocalOnly(Route(calls, l.App), port, "the dashboard")
}

func (l *Local) now() time.Time {
	if l.Now != nil {
		return l.Now()
	}

	return time.Now()
}

// verify answers for the session token with every scope, since its holder
// is the machine's user, and for a saved device token as the tailnet does.
func (l *Local) verify(secret string) (Token, bool) {
	l.mu.Lock()
	session, store := l.secret, l.store
	if store == nil {
		store = NewStore(l.Dir)
		l.store = store
	}
	l.mu.Unlock()

	if session != "" && subtle.ConstantTimeCompare([]byte(secret), []byte(session)) == 1 {
		return Token{Name: LocalToken, Scopes: Scopes}, true
	}

	return store.Verify(secret)
}

// LocalOnly refuses a request named for any host but a listener on this
// machine's port. The API behind it returns file contents, and a page on
// another site that rebinds its name to 127.0.0.1 would otherwise read them.
func LocalOnly(next http.Handler, port int, who string) http.Handler {
	allowed := map[string]bool{
		net.JoinHostPort("127.0.0.1", strconv.Itoa(port)): true,
		net.JoinHostPort("localhost", strconv.Itoa(port)): true,
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, who+" answers only on 127.0.0.1 and localhost", http.StatusForbidden)

			return
		}

		next.ServeHTTP(w, r)
	})
}
