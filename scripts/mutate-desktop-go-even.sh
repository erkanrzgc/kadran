#!/usr/bin/env bash
# Masaüstünün Go mutantlarının çift sıradaki yarısı; tek sıradakileri
# mutate-desktop-go.sh ölçer. Liste mutate-desktop.sh'ta: CI bir betiği bölemiyor,
# tek parça bütün koşuyu bekletiyordu (K-164).
#
# kapsam: desktop/ scripts/mutate-desktop.sh
set -uo pipefail
KADRAN_MUTASYON=go KADRAN_YARI=2 exec bash "$(dirname "$0")/mutate-desktop.sh"
