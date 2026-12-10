import { createTsup } from '../../tsup.base';

export default [
  createTsup({
    preset: 'node-lib',
    entry: ['src/index.ts', 'src/cli.ts'],
    clean: true,
  }),
  createTsup({
    platform: 'browser',
    entry: ['src/client.ts'],
    format: ['esm', 'cjs'],
    clean: false,
  }),
];
