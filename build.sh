#!/bin/sh
# Builds dist/PhonePad.exe from any OS with Go installed.
set -e
cd "$(dirname "$0")"
go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64 --icon winres/icon.ico --manifest gui \
  --product-name PhonePad --file-description "PhonePad phone remote" \
  --product-version 1.0.0 --file-version 1.0.0 --original-filename PhonePad.exe
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/PhonePad.exe .
