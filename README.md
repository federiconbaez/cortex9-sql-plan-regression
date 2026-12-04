# planguard — regresiones de planes de Postgres en el PR

Una query se vuelve lenta en producción porque **cambió su plan**: alguien borró un índice en una migración,
envolvió una columna en `lower()`, puso un comodín al principio de un `LIKE` o cambió un parámetro del planner. Los
tests pasan igual (el resultado es el mismo), solo que ahora la query recorre la tabla entera. `planguard` guarda
los planes de tus queries en el repo y en cada PR los vuelve a pedir y los compara **por estructura**, sin alarmas
porque los costos se movieron un poco después de un `ANALYZE`.

```
$ planguard check -queries examples/shop/queries.sql -baseline baseline.json -setup "DROP INDEX orders_user_created"
REGRESIÓN  user_recent_orders  (distancia 1, costo 217.89×)
    - costo estimado 217.9× (20 → 4358)
    - orders se leía por índice y ahora se recorre entera (Seq Scan)
    antes:
      Limit  (costo 20, filas 4)
        Sort by created_at DESC  (costo 20, filas 4)
          Index Access on orders using orders_user_created  (costo 20, filas 4)
    ahora:
      Limit  (costo 4358, filas 2)
        Sort by created_at DESC  (costo 4358, filas 2)
          Seq Scan on orders  (costo 3358, filas 2)
10 queries: 8 iguales, 0 cambios, 2 regresiones, 0 nuevas, 0 eliminadas
```

## Instalación

```
go install github.com/federiconbaez/cortex9-sql-plan-regression/cmd/planguard@latest
```

## Uso

1. Juntá las queries importantes en un archivo, cada una con su nombre:

   ```sql
   -- name: user_recent_orders
   SELECT id, total, created_at FROM orders WHERE user_id = 4242 ORDER BY created_at DESC LIMIT 20;
   ```

2. Capturá la línea de base contra una base con datos representativos y commiteala (es JSON indentado, se lee
   bien en el diff del PR):

   ```
   planguard capture -queries queries.sql -o planes.json
   ```

3. En CI, después de aplicar las migraciones del PR:

   ```
   planguard check -queries queries.sql -baseline planes.json [-json] [-min-cost-ratio 1.2] [-setup SQL]...
   planguard diff BASE.json ACTUAL.json
   ```

`-dsn` toma `$DATABASE_URL` por defecto. `-setup` (repetible) corre sentencias antes de cada `EXPLAIN` en la misma
transacción, que **siempre se descarta**: sirve para probar una migración o un `SET LOCAL` sin tocar la base.

Códigos de salida: **0** sin regresiones, **1** hay regresiones, **2** error de uso o de la base.

## Cómo funciona

1. **Captura.** `EXPLAIN (FORMAT JSON)` de cada query, sin ejecutarla, dentro de una transacción que se revierte.
2. **Canonicalización.** El árbol se reduce a lo estructural: operación, relación, índice, tipo de join,
   estrategia de agregación y claves de orden. Costos y filas no forman parte de la etiqueta. Se unifican las
   variantes que el planner alterna por ruido de estadísticas: `Gather`/`Gather Merge` y el prefijo `Parallel`
   desaparecen, la agregación en dos fases (`Partial` + `Finalize`) se vuelve una, y `Index Scan`, `Index Only
   Scan` y el par `Bitmap Heap Scan` + `Bitmap Index Scan` son el mismo **acceso por índice**.
3. **Distancia.** Distancia de edición entre árboles ordenados (Zhang–Shasha) entre los planes canónicos.
4. **Clasificación.**
   - `igual`: distancia 0, aunque cambien costos o filas.
   - `regresión`: hay cambio estructural y además el costo estimado sube al menos 1,2×, o aparece una señal roja:
     una relación que se leía por índice ahora se recorre entera, un `Nested Loop` nuevo con más de 1000 filas
     estimadas de cada lado, o un `Sort` nuevo sobre más de 10 000 filas.
   - `cambio`: cambio estructural sin ninguna de esas condiciones; se informa pero no falla el CI.

## Resultados medidos (`make demo`, en cada CI contra Postgres 17)

Esquema de ejemplo con 50 000 usuarios, 200 000 pedidos y 500 000 ítems, y 10 queries típicas.

**15 regresiones inducidas, 15 detectadas:**

| caso | distancia | costo |
|---|---|---|
| índice único de email borrado | 1 | 135× |
| `lower()` sobre columna indexada | 1 | 150× |
| aritmética sobre la columna (`user_id + 0`) | 2 | 13,8× |
| índice compuesto borrado | 1 | 218× |
| índice de la FK borrado | 4 | 86× |
| índice parcial y de fecha borrados | 1 | 3,6× |
| top-N sin índice (y `Sort` sobre toda la tabla) | 2 | 2210× |
| comodín inicial en `LIKE` | 1 | 135× |
| cast a texto de la PK (`id::text = '…'`) | 1 | 598× |
| `OR` entre una columna indexada y otra sin índice | 1 | 551× |
| `NOT IN` sin memoria para hashear la subconsulta | 3 | 12 490× |
| CTE `MATERIALIZED` que oculta el filtro | 3 | 419× |
| `enable_indexscan`/`enable_bitmapscan = off` | 4 | 1,7× |
| `enable_hashagg = off` | 2 | 3,6× |
| `enable_hashjoin`/`enable_mergejoin = off` | 3 | 2,6× |

**Ruido, 0 alertas en 60 comparaciones** (las 10 queries bajo cada caso): re-`ANALYZE` con una muestra nueva,
+5 % de pedidos e ítems, −3 % de ítems, `SET STATISTICS 1000`, reescrituras cosméticas del SQL (alias,
mayúsculas, `GROUP BY 1`) y otros valores de los parámetros.

## Límites

- Compara planes **estimados**, no tiempos: si el plan es el mismo pero los datos crecieron 100×, no avisa. Es
  para detectar cambios de plan, no para benchmarking.
- La línea de base depende de los datos de la base donde se captura: capturala y chequeala contra la misma base
  de CI (o un snapshot), no contra una vacía, donde el planner elige `Seq Scan` para todo.
- Las queries van con valores literales. Si un valor muy distinto cambia el plan (un usuario con un millón de
  pedidos), conviene una query con nombre propio para ese caso.
- Solo Postgres (`EXPLAIN (FORMAT JSON)` desde la 9.0; probado en la 17).

## Arquitectura

```
                 ┌──────────────── internal/domain/plan (puro) ────────────────┐
 queries.sql ──▶ │ ParseQueries → Canon → Distance (Zhang–Shasha) → Compare    │ ──▶ hallazgos
                 └───────────────▲──────────────────────────────▲──────────────┘
                                 │ ports.Db                     │ ports.PlanStore
                       adapters/pg (pgx, EXPLAIN JSON,     adapters/filestore
                       transacción descartada)             (JSON indentado)
 internal/app: Capture, Check, Diff        cmd/planguard: CLI, -json, códigos 0/1/2
```

`scripts/check-hexagonal.sh` verifica en CI que el dominio no importe E/S, puertos ni adaptadores.

## Desarrollo

```
make lint   # gofmt, go vet, capas, golangci-lint
make test   # go test -race -short ./...
DATABASE_URL=postgres://… make demo   # recrea examples/shop y corre la aceptación
```
