# Schema

The `schema` native module validates Geblang values against lightweight schema
dictionaries. The `schema.validator` source module wraps a schema in a reusable
`Validator` class.

This is not a full JSON Schema implementation. It is a small validation layer
for request payloads, configuration dictionaries, CLI inputs, and tests.

## Direct Validation

```gb
import schema;
import io;

let result = schema.validate(
    {"name": "Ada", "roles": ["admin"]},
    {
        "type": "object",
        "required": ["name"],
        "properties": {
            "name": {"type": "string"},
            "roles": {
                "type": "array",
                "items": {"type": "string"},
            },
        },
    }
);

io.println(result["valid"]);
io.println(result["errors"]);
```

`schema.validate(value, schemaDict)` returns:

| Key | Type | Description |
|-----|------|-------------|
| `valid` | `bool` | Whether validation passed |
| `errors` | `list<string>` | Human-readable validation errors |

## Supported Schema Keys

| Key | Applies to | Description |
|-----|------------|-------------|
| `type` | any | Expected type: a Geblang name (`string`, `int`, `float`, `decimal`, `bool`, `dict`, `list`), `null`, or the aliases `object` (dict), `array` (list) and `number` (any numeric type) |
| `enum` | any | List of allowed values |
| `nullable` | any | Also accept `null` in addition to the declared type |
| `properties` | dict | Dictionary of property schemas |
| `required` | dict | List of property names that must be present |
| `items` | list | Schema applied to each element |
| `minimum` | number | Inclusive lower bound |
| `maximum` | number | Inclusive upper bound |
| `minLength` | string | Minimum character count |
| `maxLength` | string | Maximum character count |
| `minItems` | list | Minimum element count |
| `maxItems` | list | Maximum element count |

A bound keyword applies only to values of its own kind, as in JSON Schema:
`minimum` on a string or `maxLength` on a number is ignored. `minLength` and
`maxLength` count characters the same way `string.length()` does. A bound
that is not a number (or, for the length and item keywords, not a
non-negative int) is reported as an error such as
`$: schema.minimum must be a number`. A `type` name that is not listed above
matches nothing.

Examples:

```gb
let userSchema = {
    "type": "object",
    "required": ["name", "email"],
    "properties": {
        "name": {"type": "string"},
        "email": {"type": "string"},
        "status": {"enum": ["active", "disabled"]},
        "score": {"type": "number"},
    },
};

let bad = schema.validate(
    {"name": "Ada", "status": "pending"},
    userSchema
);

io.println(bad["valid"]);
io.println(bad["errors"]);
```

Error paths start at `$` and include dotted object fields and list indexes, for
example `$.email: required field is missing` or `$.roles[0]: expected string`.

## `schema.validator`

Use `schema.validator` when the same schema is applied repeatedly.

```gb
import schema.validator as sv;
import io;

let validator = sv.of({
    "type": "object",
    "required": ["name"],
    "properties": {
        "name": {"type": "string"},
        "age": {"type": "int"},
    },
});

io.println(validator.isValid({"name": "Ada", "age": 36}));
io.println(validator.errors({"age": 36}));
```

| API | Returns | Description |
|-----|---------|-------------|
| `of(schemaDict)` | `Validator` | Create a reusable validator |
| `validate(value, schemaDict)` | `dict` | Direct wrapper around `schema.validate` |
| `Validator.validate(value)` | `dict` | Validate and return `{valid, errors}` |
| `Validator.isValid(value)` | `bool` | Return only whether validation passed |
| `Validator.errors(value)` | `list<string>` | Return all validation errors |
| `Validator.fieldErrors(value, field)` | `list<string>` | Errors for one top-level field, named without the `$.` prefix, with the path removed from each message |

A complete example with several failing fields:

<!-- doctest:run -->
```gb
import schema.validator as sv;
import io;

let userSchema = sv.of({
    "type": "object",
    "required": ["name", "email"],
    "properties": {
        "name":  {"type": "string", "minLength": 1},
        "email": {"type": "string"},
        "age":   {"type": "number", "minimum": 0},
    },
});

let valid = {"name": "Ada", "email": "ada@example.com", "age": 37};
io.println(userSchema.isValid(valid));

let bad = {"name": "", "age": -1};
io.println(userSchema.isValid(bad));
io.println(userSchema.errors(bad));
io.println(userSchema.fieldErrors(bad, "name"));
```

Output:

```text
true
false
["$.name: length 0 is below minLength 1", "$.email: required field is missing", "$.age: -1 is below minimum 0"]
["length 0 is below minLength 1"]
```

In a request handler, check `isValid` first and return error details from
`errors()` or `fieldErrors()` when validation fails. `fieldErrors` is useful in
form handling:

```gb
let errs = validator.fieldErrors({"age": "old"}, "age");
if (!errs.isEmpty()) {
    io.println(errs[0]);
}
```
