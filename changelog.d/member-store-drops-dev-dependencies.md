### Breaking — node_modules

- **A workspace member's store tree no longer links the member's own build and
  test tools.** It links the importer's `dependencies` and
  `optionalDependencies`, the `devDependencies` its `package.json` also names
  in `peerDependencies`, and the `@types` package of each of those. Its other
  `devDependencies` no longer reach every program that depends on the member;
  the member's own targets still get them through its importer's
  `node_modules`. A compile that binds one through the member's importer, a
  tsconfig `types` entry such as `@types/node` included, now fails the store
  naming the package: move it to `dependencies`, or to `peerDependencies`
  (keeping it in `devDependencies`) when the consumer provides it, and run
  `pnpm install --lockfile-only`.
