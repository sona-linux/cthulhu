#!/bin/sh

set -eux

meson setup _build --prefix=/usr --buildtype=debugoptimized
meson compile -C _build
meson install -C _build
