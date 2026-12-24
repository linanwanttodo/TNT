import { RouterProvider, createMemoryRouter } from "react-router-dom";
import Layout from "./components/Layout";
import { MainEditorProvider } from "./components/mainInput/TipTapEditor";
import { SubmenuContextProvidersProvider } from "./context/SubmenuContextProviders";
import { VscThemeProvider } from "./context/VscTheme";
import ParallelListeners from "./hooks/ParallelListeners";
import ConfigPage from "./pages/config";
import ErrorPage from "./pages/error";
import Chat from "./pages/gui";
import History from "./pages/history";
import MeetingPage from "./pages/meeting";
import Stats from "./pages/stats";
import ScheduledPage from "./pages/scheduled";
import ThemePage from "./styles/ThemePage";
import { ROUTES } from "./util/navigation";

const initialRoute =
  typeof window !== "undefined"
    ? (window as { tntInitialRoute?: string }).tntInitialRoute
    : undefined;

const router = createMemoryRouter(
  [
    {
      path: ROUTES.HOME,
      element: <Layout />,
      errorElement: <ErrorPage />,
      children: [
        {
          path: "/index.html",
          element: <Chat />,
        },
        {
          path: ROUTES.HOME,
          element: <Chat />,
        },
        {
          path: "/history",
          element: <History />,
        },
        {
          path: ROUTES.MEETING,
          element: <MeetingPage />,
        },
        {
          path: ROUTES.STATS,
          element: <Stats />,
        },
        {
          path: ROUTES.SCHEDULED,
          element: <ScheduledPage />,
        },
        {
          path: ROUTES.CONFIG,
          element: <ConfigPage />,
        },
        {
          path: ROUTES.THEME,
          element: <ThemePage />,
        },
      ],
    },
  ],
  { initialEntries: [initialRoute ?? ROUTES.HOME] },
);

/*
  ParallelListeners prevents entire app from rerendering on any change in the listeners,
  most of which interact with redux etc.
*/
function App() {
  return (
    <VscThemeProvider>
      <MainEditorProvider>
        <SubmenuContextProvidersProvider>
          <RouterProvider router={router} />
        </SubmenuContextProvidersProvider>
      </MainEditorProvider>
      <ParallelListeners />
    </VscThemeProvider>
  );
}

export default App;
