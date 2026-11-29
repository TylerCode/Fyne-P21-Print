#!/bin/sh
# Renders the app icon PNGs from cmd/nelko-print/icon.svg (macOS: Quick Look
# draws the SVG with WebKit; ImageMagick masks and scales it).
#   cmd/nelko-print/icon.png  512 px, embedded in the app (window/Dock icon)
#   winres/icon.png           256 px, the Windows .exe icon
# Quick Look draws on white, so the background is drawn to the edges and the
# rounded tile is cut out with a mask afterwards (no light fringe).
set -e
cd "$(dirname "$0")/.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
sed 's|<rect x="100" y="100" width="824" height="824" rx="185" fill="url(#bg)"/>|<rect x="0" y="0" width="1024" height="1024" fill="url(#bg)"/>|' \
	cmd/nelko-print/icon.svg > "$tmp/icon.svg"
qlmanage -t -s 1024 -o "$tmp" "$tmp/icon.svg" > /dev/null
magick -size 1024x1024 xc:black -fill white -draw "roundrectangle 100,100 923,923 185,185" "$tmp/mask.png"
magick "$tmp/icon.svg.png" "$tmp/mask.png" -alpha off -compose CopyOpacity -composite "$tmp/icon1024.png"
magick "$tmp/icon1024.png" -resize 512x512 cmd/nelko-print/icon.png
magick "$tmp/icon1024.png" -resize 256x256 winres/icon.png
echo "wrote cmd/nelko-print/icon.png and winres/icon.png"
