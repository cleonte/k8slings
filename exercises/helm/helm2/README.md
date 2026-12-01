# helm2: whitespace is structure

YAML means what its indentation says, and a template that pastes a block into a file has to paste it at the right depth. Helm gives you `toYaml` (a value as YAML), `indent N` (put N spaces in front of every line) and `nindent N` (a newline, then the same). `{{-` eats the whitespace before a tag, which is how templates keep their own tags from leaving blank lines.

The `web` chart takes its `resources` from `values.yaml`, and the Deployment does not render. Read what Helm says, then look at the rendered line it points to.

Only `helm template` is run on the chart (no cluster, no install).
