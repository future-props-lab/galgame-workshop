import {createRoot} from 'react-dom/client';
import {CoreWorkspace, configureCorePlatform} from '@fpl/core-ui';
import '@fpl/core-ui/style.css';
configureCorePlatform({apiPrefix: '/v1/core', routePrefix: '/core', csrfCookie: 'dsh_galgame_workshop_csrf', brandAsset: '/app-icon.svg', product: {name: 'Galgame 工坊', projectsUrl: '/apps/galgame-workshop'}});
createRoot(document.getElementById('root')!).render(<CoreWorkspace />);
