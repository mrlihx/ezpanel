import { loadLanguage } from './i18n';
import './styles/global.css';

void loadLanguage().then(() => import('./mountPanel'));
