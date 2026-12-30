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
# values there.

# The schema path of a values path: a.b -> properties.a.properties.b
def at($path): reduce ($path | split(".")[]) as $key ([]; . + ["properties", $key]);

# Every "@extra" key, as {path, description}.
def extras: [$values | splits("\n") | capture("^## @extra +(?<path>[^ ]+) +(?<description>.*\\S)\\s*$")];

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

reduce (extras + undeclared)[] as $extra (.;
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
| .properties.ngrok.properties.features.properties.compute.properties |= (
    .mode.enum = ["disabled", "poll", "remoteAccess"]
    | .metadata.additionalProperties = {type: "string"}
    | .replicaNamespace.maxLength = 63
    | .replicaNamespace.pattern = "^([a-z0-9]([-a-z0-9]*[a-z0-9])?)?$"
  )
| .properties.components.properties.computeGateway.properties.replicaCount |= (.type = "integer" | .minimum = 1)
