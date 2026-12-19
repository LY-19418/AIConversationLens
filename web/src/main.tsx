import React from 'react';
import ReactDOM from 'react-dom/client';
import App from './App';
import 'highlight.js/styles/github.css';
import './styles/tokens.css';
import './styles/global.css';
import './styles/layout.css';
import './styles/category.css';
import './styles/question-list.css';
import './styles/preview.css';
import './styles/pages.css';
import './styles/workbench.css';
import './styles/tasks.css';

ReactDOM.createRoot(document.getElementById('root') as HTMLElement).render(
  <React.StrictMode>
    <App />
  </React.StrictMode>,
);
