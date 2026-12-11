import { lazy, Suspense } from "react"
import { Spin } from "antd"
import { BrowserRouter, Route, Routes } from "react-router"
import Login from "@/pages/Login"
import RequireAuth from "@/features/auth/RequireAuth"

const MainLayout = lazy(() => import("@/components/layout/MainLayout"))
const FileExplorer = lazy(() => import("@/features/browse/components/FileExplorer"))
const TrashExplorer = lazy(() => import("@/features/browse/components/TrashExplorer"))
const Settings = lazy(() => import("@/pages/Settings"))
const SharedDownload = lazy(() => import("@/features/downloadLinks/SharedDownload"))
const FileDrop = lazy(() => import("@/features/fileRequests/FileDrop"))
const MyShares = lazy(() => import("@/features/myShares/MyShares"))

export default function App() {
  return (
    <BrowserRouter>
      <Suspense fallback={<Spin fullscreen />}>
        <Routes>
          <Route path="/share" element={<SharedDownload />} />
          <Route path="/request" element={<FileDrop />} />
          <Route path="/login" element={<Login />} />
          <Route element={<RequireAuth><MainLayout /></RequireAuth>}>
            <Route
              path="/"
              element={<FileExplorer />}
            />
            <Route
              path="/search"
              element={<FileExplorer />}
            />
            <Route
              path="/trash"
              element={<TrashExplorer />}
            />
            <Route path="/favorites" element={<FileExplorer favorites />} />
            <Route path="/my-shares" element={<MyShares />} />
          </Route>
          <Route path="/settings/external-storage" element={<RequireAuth><Settings /></RequireAuth>} />
          <Route path="/settings/external-tools" element={<RequireAuth><Settings /></RequireAuth>} />
          <Route
            path="/settings/processing?"
            element={<RequireAuth><Settings /></RequireAuth>}
          />
        </Routes>
      </Suspense>
    </BrowserRouter>
  )
}
