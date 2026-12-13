package web

import "embed"

// Assets embeds the Unbound Monochrome Desktop Pro Workbench and optional T3 Code companion script.
//
//go:embed index.html app.css app.js t3-unbound.js
var Assets embed.FS
