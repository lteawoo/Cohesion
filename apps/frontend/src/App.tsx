import { lazy, Suspense } from "react"
import { Spin } from "antd"
import { createBrowserRouter, createRoutesFromElements, Route, RouterProvider } from "react-router"
import DraftHistoryGuard from "@/components/DraftHistoryGuard"
import Login from "@/pages/Login"
import RequireAuth from "@/features/auth/RequireAuth"

const MainLayout = lazy(() => import("@/components/layout/MainLayout"))
const FileExplorer = lazy(() => import("@/features/browse/components/FileExplorer"))
const TrashExplorer = lazy(() => import("@/features/browse/components/TrashExplorer"))
const Settings = lazy(() => import("@/pages/Settings"))
const SharedDownload = lazy(() => import("@/features/downloadLinks/SharedDownload"))
const FileDrop = lazy(() => import("@/features/fileRequests/FileDrop"))
const MyShares = lazy(() => import("@/features/myShares/MyShares"))
const Storage = lazy(() => import("@/features/storage/Storage"))

const router = createBrowserRouter(
  createRoutesFromElements(
    <Route element={<DraftHistoryGuard />}>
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
        <Route path="/storage" element={<Storage />} />
        <Route path="/my-shares" element={<MyShares />} />
      </Route>
      <Route path="/settings/:section?" element={<RequireAuth><Settings /></RequireAuth>} />
    </Route>
  )
)

export default function App() {
  return (
    <Suspense fallback={<Spin fullscreen />}>
      <RouterProvider router={router} />
    </Suspense>
  )
}
