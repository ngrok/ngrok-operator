# Closes the generated values schema, so a typo in a values path fails the
# render instead of being silently ignored. Run over values.schema.json after
# readme-generator, with values.yaml in $values: see the Makefile.
#
# readme-generator leaves every object open, and leaves out the keys documented
# with "@extra", which have no value in values.yaml for it to read. Those keys
# are put back first, then every object with a known key set is closed.
#
# An object with no "properties" is a free-form map (labels, annotations,
# extraEnv, resources) and stays open. So does the root: Helm keeps subchart
# values there, and templates/_legacy-values.tpl reports a pre-0.25 top-level
# key itself, naming the path it moved to.

# The schema path of a values path: a.b -> properties.a.properties.b
def at($path): reduce ($path | split(".")[]) as $key ([]; . + ["properties", $key]);

# Every "@extra" key, as {path, description}.
def extras: [$values | splits("\n") | capture("^## @extra +(?<path>[^ ]+) +(?<description>.*\\S)\\s*$")];

# LEGACY-values-layout: delete this list together with templates/_legacy-values.tpl
# and the apiKey/authtoken check in templates/credentials-secret.yaml.
# Keys the chart no longer reads but a template still catches by name, to fail
# with the path they moved to. Closing them out of the schema would replace that
# message with "additional properties not allowed", which is the error a user
# upgrading from 0.24 is least able to act on.
def legacy: [
  {path: "ngrok.credentials.apiKey",
   description: "Not read since 0.25: replaced by ngrok.credentials.accessToken. Accepted here only so the chart can fail saying so."},
  {path: "ngrok.credentials.authtoken",
   description: "Not read since 0.25: replaced by ngrok.credentials.accessToken. Accepted here only so the chart can fail saying so."}
];

# Keys for features removed in 1.0. templates/_removed-values.tpl fails the
# render when one is set, naming the feature, which says more than "additional
# properties not allowed".
def removed: [
  {path: "ngrok.features.bindings",
   description: "Removed in 1.0 with Kubernetes bindings. Accepted here only so the chart can fail saying so."},
  {path: "components.bindingsForwarder",
   description: "Removed in 1.0 with Kubernetes bindings. Accepted here only so the chart can fail saying so."}
];

# Keys the chart reads but values.yaml does not document yet. They are accepted
# so closing their parent does not break a values file that already works. Move
# each one into values.yaml as "@extra" and drop it from here: a values.yaml
# change regenerates the README too, which this file cannot do.
def undeclared: [
  {path: "components.common.resources",
   description: "Resource requests and limits, for every component that takes components.common."}
];

# A component override that takes the shape of a shared setting points at it, so
# the override is checked the same way: components.agent.log.levle is rejected
# like ngrok.log.levle, rather than merged and silently dropped. An override of
# a free-form map (podAnnotations, extraEnv) has no shape and stays open.
def mirrors: {
  "log": {"$ref": "#/properties/ngrok/properties/log"},
  "nodeAffinityPreset": {"$ref": "#/properties/components/properties/common/properties/nodeAffinityPreset"}
};

# Objects left open although values.yaml gives them a default with keys in it,
# because the template hands the whole map to toYaml: every field Kubernetes
# accepts is valid, not just the ones that have a chart default. The other
# components' "resources" are documented with "@extra", so they have no key set
# and the walk below leaves them open already.
def opened: [
  "components.cleanupHook.resources"
];

# Types the generator cannot infer. It reads a type off the value in
# values.yaml, so a setting that takes more than one shape comes out as
# whichever shape its default happens to be. The component overrides that
# point at these pick the widened type up with them.
def widened: {
  # Documented as "debug, info, error, panic, or an integer for more verbose
  # debug levels", but its default is "" so it generates as a string.
  "ngrok.log.level": ["string", "integer"]
};

reduce (extras + legacy + removed + undeclared)[] as $extra (.;
  if getpath(at($extra.path) | .[:-1]) == null then
    error("values.yaml documents @extra \($extra.path), but the schema has no \($extra.path | split(".") | .[:-1] | join(".")) object")
  elif getpath(at($extra.path)) == null then
    # No type or default: the key has no chart default, and Kubernetes' own
    # applies until one is set. An override of a shared setting points at it,
    # so it is closed the same way.
    setpath(at($extra.path);
      {description: $extra.description}
      + (mirrors[$extra.path | capture("^components\\.[^.]+\\.(?<key>.+)$").key // ""] // {}))
  else . end)
| reduce (widened | to_entries[]) as $w (.;
    if getpath(at($w.key)) == null
    then error("close-schema.jq widens \($w.key), but the schema has no such key")
    else setpath(at($w.key) + ["type"]; $w.value) end)
| .properties |= walk(
    if type == "object" and has("properties")
    then . + {additionalProperties: false}
    else . end)
| reduce opened[] as $path (.;
    if getpath(at($path)) == null
    then error("close-schema.jq leaves \($path) open, but the schema has no such key")
    else delpaths([at($path) + ["additionalProperties"]]) end)
