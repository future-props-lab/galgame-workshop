import {runDesktop} from '@fpl/desktop-runtime';
import {fileURLToPath} from 'node:url';
await runDesktop({root:fileURLToPath(new URL('../',import.meta.url)),applicationId:'dsh-galgame-workshop',title:'Galgame 工坊'});
