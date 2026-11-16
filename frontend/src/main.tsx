import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import '@fontsource-variable/inter'
import './index.css'
import App from './App.tsx'
import { BrowserRouter, Routes, Route, Navigate } from 'react-router'
import Logs from './pages/Logs.tsx'
import ProjectHomepage from './pages/ProjectHomepage.tsx'
import Metrics from './pages/Metrics.tsx'
import Traces from './pages/Traces.tsx'
import HomePage from './pages/Home.tsx'


createRoot(document.getElementById('root')!).render(
  <StrictMode>
  <BrowserRouter>
    <Routes>
      <Route element={<App />}>
        <Route index element={<HomePage />} />
        <Route path="logs" element={<Logs />} />
        <Route path="project">
          <Route index element={<ProjectHomepage section="overview" />} />
          <Route path="services" element={<ProjectHomepage section="services" />} />
          <Route path="environment" element={<ProjectHomepage section="environment" />} />
          <Route path="collector" element={<ProjectHomepage section="collector" />} />
        </Route>
        <Route path="metrics" element={<Metrics />} />
        <Route path="traces" element={<Traces />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  </BrowserRouter>
  </StrictMode>,
)
