#!/usr/bin/env bash
# Demo de aceptación: carga el esquema de ejemplo, captura la línea de base, simula una migración que borra un
# índice y corre las 15 regresiones inducidas y los 6 tipos de ruido contra Postgres real.
set -euo pipefail
bin="$(realpath "${1:?uso: demo.sh BIN}")"
cd "$(dirname "$0")/.."
: "${DATABASE_URL:?hace falta DATABASE_URL (Postgres descartable)}"
out=demo-out; mkdir -p "$out"
psql "$DATABASE_URL" -q -v ON_ERROR_STOP=1 -f examples/shop/schema.sql
echo "## planguard capture"
"$bin" capture -queries examples/shop/queries.sql -o "$out/baseline.json"
echo
echo "## planguard check, sin cambios (exit 0 esperado)"
"$bin" check -queries examples/shop/queries.sql -baseline "$out/baseline.json"
echo
echo "## planguard check, con una migración que borra orders_user_created (exit 1 esperado)"
set +e
"$bin" check -queries examples/shop/queries.sql -baseline "$out/baseline.json" -setup "DROP INDEX orders_user_created"
rc=$?
set -e
[ "$rc" -eq 1 ] || { echo "se esperaba exit 1, dio $rc"; exit 1; }
echo
echo "## aceptación: 15 regresiones inducidas y 6 tipos de ruido"
go test -count=1 -v -run TestAcceptance ./internal/acceptance/ | tee "$out/acceptance.txt" | grep -E 'regresión |ruido |RESULTADO|^(--- |ok|FAIL)'
grep -q 'RESULTADO regresiones detectadas: 15 de 15' "$out/acceptance.txt"
grep -q 'RESULTADO alertas por ruido: 0 en' "$out/acceptance.txt"
grep -q '^ok' "$out/acceptance.txt"
