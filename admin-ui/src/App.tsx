import { Navigate, Route, Routes } from "react-router-dom";
import Layout from "./components/Layout";
import ProtectedRoute from "./components/ProtectedRoute";
import { AuthProvider } from "./lib/auth";
import Apps from "./pages/Apps";
import DataBrowser from "./pages/DataBrowser";
import Endpoints from "./pages/Endpoints";
import Login from "./pages/Login";
import Logs from "./pages/Logs";
import Overview from "./pages/Overview";
import Security from "./pages/Security";
import Simulator from "./pages/Simulator";
import Storage from "./pages/Storage";

export default function App() {
  return (
    <AuthProvider>
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route
          element={
            <ProtectedRoute>
              <Layout />
            </ProtectedRoute>
          }
        >
          <Route path="/overview" element={<Overview />} />
          <Route path="/apps" element={<Apps />} />
          <Route path="/apps/:appCode/endpoints" element={<Endpoints />} />
          <Route path="/apps/:appCode/security" element={<Security />} />
          <Route path="/apps/:appCode/data" element={<DataBrowser />} />
          <Route path="/tools/simulator" element={<Simulator />} />
          <Route path="/logs" element={<Logs />} />
          <Route path="/settings/storage" element={<Storage />} />
        </Route>
        <Route path="*" element={<Navigate to="/overview" replace />} />
      </Routes>
    </AuthProvider>
  );
}
