### Fixed

- **Two targets of one package can stage one dependency's declaration.** A
  moved layout links each dependency declaration into the target's output
  directory, and `ctx.actions.declare_file` took the module path, which is the
  package's rather than the target's. Two consumers in one package therefore
  claimed one output and failed analysis with conflicting `SymlinkAction`s.
  The link now goes under `<name>.links/`; the compiler reaches a staged
  declaration through the overlay at its module path, so only a rule reading
  the output path by hand sees the move. A runtime alias keeps its module path,
  which is where a runtime resolves it.
