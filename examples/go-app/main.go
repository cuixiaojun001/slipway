package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "<main style='font-family:system-ui;padding:48px'><h1>It works.</h1><p>This Go app was deployed with Slipway.</p><p>DATABASE_URL set: %v</p></main>", os.Getenv("DATABASE_URL") != "")
	})
	http.ListenAndServe(":8080", nil)
}
