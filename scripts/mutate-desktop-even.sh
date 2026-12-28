#!/usr/bin/env bash
# Masaüstü arayüz mutantlarının çift sıradaki yarısı; tek sıradakileri
# mutate-desktop.sh ölçer. Liste mutate-desktop.sh'ta: CI bir betiği bölemiyor,
# tek parça bütün koşuyu bekletiyordu (K-164).
#
# kapsam: desktop/ scripts/mutate-desktop.sh
set -uo pipefail
KADRAN_YARI=2 exec bash "$(dirname "$0")/mutate-desktop.sh"
