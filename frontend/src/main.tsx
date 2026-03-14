import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import './index.css'
import App from './App.tsx'
import { BrowserRouter, Routes, Route } from 'react-router'
import Logs from './pages/Logs.tsx'
import ProjectHomepage from './pages/ProjectHomepage.tsx'
import Metrics from './pages/Metrics.tsx'
import HomePage from './pages/Home.tsx'


createRoot(document.getElementById('root')!).render(
  <StrictMode>
  <BrowserRouter>
    <Routes>
      <Route path="/" element={<App page={<HomePage />} />} />
      <Route path="/logs" element={<App page={<Logs />} />} /> 
      <Route path="project">
        <Route index element={<App page={<ProjectHomepage />} />} />
        <Route path="collector" element={<App page={<ProjectHomepage />} />} />
      </Route>
      <Route path="/metrics" element={<App page={<Metrics />} />} />
    </Routes>
  </BrowserRouter>
  </StrictMode>,
)
