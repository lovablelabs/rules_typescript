"""Writes workspace publication manifests or scopes projected from runtime File pairs."""

load("//ts/private:toolchain.bzl", "get_tools_toolchain")

def _scope_check(source, runtime):
    return json.encode({"source": source.path, "runtime": runtime.path, "scope": source.short_path, "scope_root": source.owner.workspace_root})

def manifest_action(ctx, src, out, tsx_extension = None, runtime_targets = None, declaration_targets = None, scope_pairs = None):
    """Writes `src` as built to `out`.

    `scope_pairs`, a compile's module pairs list (_module_pairs_list), stages `src` as a package scope at
    `out` with the targets of the modules it governs there, in place of `runtime_targets`.
    """
    inputs = [src]
    transitive = []
    args = ctx.actions.args()
    args.use_param_file("@%s", use_always = False)
    args.set_param_file_format("multiline")
    if tsx_extension != None:
        args.add("-tsx=" + tsx_extension)
    if runtime_targets != None:
        args.add("-runtime_targets=" + json.encode(runtime_targets))
    if declaration_targets != None:
        args.add("-declaration_targets=" + json.encode(declaration_targets))
    if scope_pairs != None:
        args.add("-scope_target=" + _scope_check(src, out))
        args.add(scope_pairs.list, format = "-module_pairs=%s")
        inputs.append(scope_pairs.list)
        transitive.append(scope_pairs.records)
    args.add(src)
    args.add(out)
    ctx.actions.run(
        inputs = depset(inputs, transitive = transitive),
        outputs = [out],
        executable = get_tools_toolchain(ctx).tsaction,
        arguments = ["manifest", args],
        mnemonic = "TsManifest",
        progress_message = "TsManifest %{label}",
    )

def runtime_scope_inputs(args, scopes):
    """Adds the -runtime_scope checks and their module pairs list to args; returns a depset of what they read."""
    inputs = []
    pairs = None
    for scope in scopes:
        args.add("-runtime_scope=" + _scope_check(scope.source, scope.runtime))
        inputs.extend([scope.source, scope.runtime])
        if pairs != None and scope.module_pairs.list != pairs.list:
            fail("runtime scope checks of one action name the module pairs lists '{}' and '{}'. Did you mean to check them in separate actions?".format(pairs.list.path, scope.module_pairs.list.path))
        pairs = scope.module_pairs
    if pairs == None:
        return depset(inputs)
    args.add(pairs.list, format = "-module_pairs=%s")
    return depset(inputs + [pairs.list], transitive = [pairs.records])
