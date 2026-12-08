#!/bin/sh
# Renders the app's icons from the drawings beside this script:
#
#   icon.svg                 -> resources/icon.png, which mygo build makes the
#                               icon on Windows and Linux
#   macos.svg, macos-32.svg,
#   macos-16.svg             -> icon/AppIcon.icns, macOS's (macos.icon in
#                               mygo.json): the small sizes are drawn apart
#   tray.svg                 -> internal/app/resources/tray.png
#
# Run it after changing a drawing, and commit what it writes. It needs
# rsvg-convert (brew install librsvg) and, for the .icns, a Mac's iconutil.
set -eu
cd "$(dirname "$0")"

mkdir -p ../resources
rsvg-convert -w 1024 -h 1024 icon.svg -o ../resources/icon.png
rsvg-convert -w 32 -h 32 tray.svg -o ../internal/app/resources/tray.png

set_dir=$(mktemp -d)/AppIcon.iconset
mkdir "$set_dir"
rsvg-convert -w 16 -h 16 macos-16.svg -o "$set_dir/icon_16x16.png"
rsvg-convert -w 32 -h 32 macos-32.svg -o "$set_dir/icon_16x16@2x.png"
rsvg-convert -w 32 -h 32 macos-32.svg -o "$set_dir/icon_32x32.png"
rsvg-convert -w 64 -h 64 macos.svg -o "$set_dir/icon_32x32@2x.png"
for size in 128 256 512; do
	rsvg-convert -w "$size" -h "$size" macos.svg -o "$set_dir/icon_${size}x${size}.png"
	rsvg-convert -w $((size * 2)) -h $((size * 2)) macos.svg -o "$set_dir/icon_${size}x${size}@2x.png"
done
iconutil -c icns "$set_dir" -o AppIcon.icns
rm -r "$(dirname "$set_dir")"
