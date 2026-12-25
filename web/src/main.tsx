import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/vazirmatn'
import { App } from './App'
import { I18nProvider } from './i18n'
import './styles/tokens.css'
import './styles/base.css'
import './styles/components.css'
import './styles/case-visual.css'
import './styles/shell.css'
import './styles/builder.css'
import './styles/appliances.css'
import './styles/account.css'

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <I18nProvider>
      <App />
    </I18nProvider>
  </StrictMode>,
)
