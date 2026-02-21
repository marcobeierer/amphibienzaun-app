package main

import (
	"fmt"
	"net/http"
)

func (qq *App) handleManifest(rw http.ResponseWriter, req *http.Request) {
	rw.Header().Set("Content-Type", "application/manifest+json")
	fmt.Fprint(rw, `{
	  "name": "Amphibienzaun App",
	  "short_name": "Amphibienzaun",
	  "start_url": "/",
	  "display": "standalone",
	  "background_color": "#f7f4ea",
	  "theme_color": "#2f5d50",
	  "lang": "de-CH",
	  "icons": [
	    {
	      "src": "/static/frog-icon.svg",
	      "sizes": "any",
	      "type": "image/svg+xml",
	      "purpose": "any"
	    }
	  ]
	}`)
}

func (qq *App) handleServiceWorker(rw http.ResponseWriter, req *http.Request) {
	file, err := runtimeFiles.ReadFile("static/service-worker.js")
	if err != nil {
		http.Error(rw, "Service Worker nicht verfügbar", http.StatusInternalServerError)
		return
	}
	rw.Header().Set("Content-Type", "application/javascript")
	_, _ = rw.Write(file)
}
