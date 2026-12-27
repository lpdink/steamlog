// Command steamlog reports activity from local Steam caches.
package main

import (
	"os"
	"time"

	"github.com/lpdink/steamlog/internal/achievements"
	"github.com/lpdink/steamlog/internal/catalog"
	"github.com/lpdink/steamlog/internal/screenshots"
)

func main() {
	src := sources{enrich: catalog.Enrich, load: achievements.Load, list: screenshots.List}
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, src, time.Now().UTC()))
}
