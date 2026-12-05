import { createTsup } from '../../tsup.base';

export default createTsup({
  preset: 'node-lib',
  entry: {
    index: 'src/index.ts',
    render: 'src/render.ts',
    edition: 'src/edition.ts',
    site: 'src/site.ts',
  },
});
