package main

import (
	"fmt"
	"net/http"
)

func (app *application) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		defer func() {
			if err := recover(); err != nil {
				w.Header().Set("Connection", "close")

				app.serverErrorResponse(w, r, fmt.Errorf("%s", err))
			}
		}()

		next.ServeHTTP(w, r)
	})
}

func (app *application) requireAuthenticated(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, err := app.sessionStore.Get(r, "auth-session")
		if err != nil {
			app.logger.Warn("failed to load session", "error", err)
		}

		var authenticated bool
		if err == nil && session != nil {
			val, ok := session.Values["authenticated"].(bool)
			authenticated = ok && val
		}

		if !authenticated {
			w.Header().Add("Vary", "HX-Request")
			if isHTMXPartialRequest(r) {
				w.Header().Set("HX-Redirect", "/")
				w.WriteHeader(http.StatusOK)
				return
			}
			// Redirect to login page if not authenticated
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}

		next(w, r)
	}
}
