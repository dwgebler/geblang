# Data stores

Geblang ships database, Redis, configuration, and schema-validation modules for
application storage and infrastructure code. These modules are documented on
separate pages because they each have different lifecycle and API conventions.

- [Database](16-data-stores/01-database.md): SQL connections, portable query
  binding, transactions, prepared statements, streaming rows, pool
  configuration, stats, and migrations.
- [Redis](16-data-stores/02-redis.md): RESP client for strings, counters, expiry,
  lists, sets, hashes, and raw Redis commands.
- [Config](16-data-stores/03-config.md): layered dictionaries, recursive merges,
  dotted-path access, parsing, and immutable-style `Config` objects.
- [Schema](16-data-stores/04-schema.md): lightweight value validation and the
  `schema.validator.Validator` wrapper.

Use the class APIs for application code when a module provides them. Lower-level
function APIs remain available for adapters, tests, and framework internals.
