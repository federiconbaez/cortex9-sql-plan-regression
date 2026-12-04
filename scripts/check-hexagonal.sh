#!/usr/bin/env bash
# El dominio no depende de puertos, adaptadores, app ni de E/S. Los puertos no dependen de adaptadores ni de app.
set -euo pipefail
mod="$(go list -m)"
fail=0
io='^(os|os/exec|os/signal|net|net/.*|io|io/fs|io/ioutil|bufio|syscall|log|log/slog|encoding/json|database/sql)$'
while read -r pkg imports; do
  for imp in $imports; do
    if [[ "$imp" =~ $io ]] || [[ "$imp" == "$mod/internal/adapters"* ]] || [[ "$imp" == "$mod/internal/app"* ]] || [[ "$imp" == "$mod/internal/ports"* ]]; then
      echo "::error::$pkg importa $imp"; fail=1
    fi
  done
done < <(go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/domain/...)
while read -r pkg imports; do
  for imp in $imports; do
    if [[ "$imp" == "$mod/internal/adapters"* ]] || [[ "$imp" == "$mod/internal/app"* ]]; then
      echo "::error::$pkg importa $imp"; fail=1
    fi
  done
done < <(go list -f '{{.ImportPath}} {{join .Imports " "}}' ./internal/ports/... 2>/dev/null || true)
[ $fail -eq 0 ] && echo "hexagonal OK"
exit $fail
