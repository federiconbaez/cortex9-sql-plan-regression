# CONTRATO — cortex9-sql-plan-regression (`planguard`)

## Dolor
Una query se vuelve lenta en producción porque cambió su plan (se borró un índice, alguien envolvió la columna en
`lower()`, cambió un parámetro del planner) y nadie lo vio en el PR: los tests pasan igual, solo que el plan ahora
recorre la tabla entera.

## Mecanismo
1. **Captura** (adaptador Postgres): para cada query de un archivo `-- name: x`, `EXPLAIN (FORMAT JSON)` dentro de
   una transacción que se descarta (así se pueden aplicar cambios de prueba con `SET LOCAL` o DDL).
2. **Canonicalización (dominio)**: el árbol se reduce a lo estructural (operación, relación, índice, tipo de join,
   estrategia de agregación, claves de orden). Se descartan costos y filas como etiqueta, y se unifican variantes
   que el planner alterna por ruido de estadísticas: `Gather`/`Gather Merge` y el prefijo `Parallel`, `Index Only
   Scan` ≡ `Index Scan`, y `Bitmap Heap Scan` + `Bitmap Index Scan` ≡ acceso por índice.
3. **Distancia (dominio)**: distancia de edición de árboles ordenados (Zhang–Shasha) entre los planes canónicos.
4. **Clasificación (dominio)**: `igual` si la distancia es 0 (aunque cambien costos o filas estimadas: eso es ruido
   de estadísticas); `regresión` si hay cambio estructural y además el costo total estimado sube ≥ 1,2× o aparece
   una señal roja (una relación que se accedía por índice ahora se recorre entera; un `Nested Loop` nuevo con
   ambos lados > 1000 filas estimadas; un `Sort` nuevo sobre > 10 000 filas); `cambio` en otro caso.

## Puertos
- `Db`: `Explain(query, setup)` → plan.
- `PlanStore`: guardar y leer la línea de base (JSON con SQL y plan por nombre).
- El `Differ` es el dominio (distancia + clasificación); no necesita adaptador.

## CLI
```
planguard capture [-dsn URL] -queries FILE.sql -o BASELINE.json
planguard check   [-dsn URL] -queries FILE.sql -baseline BASELINE.json [-min-cost-ratio 1.2] [-setup SQL] [-json]
planguard diff    BASE.json CURRENT.json [-json]
```
`-dsn` por defecto es `DATABASE_URL`. Códigos: 0 sin regresiones, 1 hay regresiones, 2 error.

## Aceptación
- Esquema de ejemplo (usuarios, pedidos, ítems) con datos sintéticos en Postgres real.
- **15 regresiones inducidas** (índices borrados, funciones sobre columnas indexadas, comodín inicial, casts
  implícitos, `OR` entre columnas, `NOT IN`, CTE materializada, parámetros del planner): **15 de 15** detectadas.
- **Ruido** (re-`ANALYZE`, +5 % de filas, −3 % de filas, cambios cosméticos del SQL, otro valor de parámetro,
  estadísticas más finas): **0 alertas** sobre todas las queries.
- Tests de dominio: distancia de edición (casos conocidos), canonicalización y clasificación.
