package server

import (
	"io"
	"net/http"
)

func handleAccountDeletionRequests(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Delete your Easy English account</title>
</head>
<body>
<main>
<h1>Delete your Easy English account</h1>
<p>In Easy English, open Profile and select Delete Account.</p>
<p>If you cannot use the app, email <a href="mailto:support@easy-english.uz?subject=Easy%20English%20account%20deletion">support@easy-english.uz</a> from your account email address. Ask for account deletion and include the email address associated with your Easy English account. Support may need to verify ownership. Never send passwords or sign-in codes.</p>
</main>
</body>
</html>`)
}
