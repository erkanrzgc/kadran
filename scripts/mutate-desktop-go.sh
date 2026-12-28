#!/usr/bin/env bash
# Masaüstünün Go mutantları: hepsi mutate-desktop.sh'ta, arayüzünkilerle
# konu konu yan yana. Ayrı betik, çünkü CI betikleri parçalara böler (K-164)
# ve ikisi birlikte tek parçayı 26 dakikaya çıkarıyordu.
#
# kapsam: desktop/ scripts/mutate-desktop.sh
set -uo pipefail
KADRAN_MUTASYON=go exec bash "$(dirname "$0")/mutate-desktop.sh"
