import { useContext, useEffect } from "react";
import { Outlet, useLocation, useNavigate } from "react-router-dom";
import styled from "styled-components";
import { CustomScrollbarDiv } from ".";
import { AuthProvider } from "../context/Auth";
import { IdeMessengerContext } from "../context/IdeMessenger";
import { LocalStorageProvider } from "../context/LocalStorage";
import { useWebviewListener } from "../hooks/useWebviewListener";
import { useAppDispatch, useAppSelector } from "../redux/hooks";
import { setCodeToEdit } from "../redux/slices/editState";
import { setPendingRoute, setShowDialog } from "../redux/slices/uiSlice";
import { enterEdit, exitEdit } from "../redux/thunks/edit";
import { saveCurrentSession } from "../redux/thunks/session";
import { fontSize, isMetaEquivalentKeyPressed } from "../util";
import { ROUTES } from "../util/navigation";
import { FatalErrorIndicator } from "./config/FatalErrorNotice";
import TextDialog from "./dialogs";
import { useMainEditor } from "./mainInput/TipTapEditor";
import AgentWindowShell, {
  isAgentWindowSurface,
} from "./AgentWindow/AgentWindowShell";
import OSRContextMenu from "./OSRContextMenu";

const LayoutTopDiv = styled(CustomScrollbarDiv)<{ $fill: boolean }>`
  height: 100%;
  position: relative;
  overflow-x: hidden;

  ${(props) =>
    props.$fill &&
    `
    display: flex;
    flex-direction: column;
    min-height: 0;
    overflow: hidden;
    /* Let the chat shell paint the single surface, otherwise this wrapper's
       sidebar colour shows through at the edges and looks like a colour band. */
    background: transparent;
  `}
`;

const GridDiv = styled.div<{ $fill: boolean }>`
  display: grid;
  grid-template-rows: minmax(0, 1fr) auto;
  overflow-x: visible;

  ${(props) =>
    props.$fill
      ? `
    height: 100%;
    min-height: 0;
    overflow: hidden;
  `
      : `
    height: 100vh;
  `}
`;

const Layout = () => {
  const navigate = useNavigate();
  const location = useLocation();
  const dispatch = useAppDispatch();
  const ideMessenger = useContext(IdeMessengerContext);

  const { mainEditor } = useMainEditor();
  const dialogMessage = useAppSelector((state) => state.ui.dialogMessage);

  const showDialog = useAppSelector((state) => state.ui.showDialog);
  const pendingRoute = useAppSelector((state) => state.ui.pendingRoute);

  // System slash commands (/plugins, /mcp) ask for a route through redux
  // because thunks have no router access; Layout is the one place that
  // both lives inside the router and is always mounted.
  useEffect(() => {
    if (pendingRoute) {
      navigate(pendingRoute);
      dispatch(setPendingRoute(undefined));
    }
  }, [pendingRoute, navigate, dispatch]);
  const isInEdit = useAppSelector((store) => store.session.isInEdit);
  const isHome =
    location.pathname === ROUTES.HOME ||
    location.pathname === ROUTES.HOME_INDEX;

  useWebviewListener(
    "newSession",
    async () => {
      navigate(ROUTES.HOME);
      if (isInEdit) {
        await dispatch(exitEdit({}));
      } else {
        await dispatch(
          saveCurrentSession({
            openNewSession: true,
            generateTitle: true,
          }),
        );
      }
    },
    [isInEdit],
  );

  useWebviewListener(
    "isContinueInputFocused",
    async () => {
      return false;
    },
    [isHome],
    isHome,
  );

  useWebviewListener(
    "focusContinueInputWithNewSession",
    async () => {
      navigate(ROUTES.HOME);
      if (isInEdit) {
        await dispatch(
          exitEdit({
            openNewSession: true,
          }),
        );
      } else {
        await dispatch(
          saveCurrentSession({
            openNewSession: true,
            generateTitle: true,
          }),
        );
      }
    },
    [isHome, isInEdit],
    isHome,
  );

  useWebviewListener(
    "addModel",
    async () => {
      ideMessenger.post("settings/openEditor", { tab: "models" });
    },
    [navigate],
  );

  useWebviewListener(
    "navigateTo",
    async (data) => {
      if (data.toggle && location.pathname === data.path) {
        navigate("/");
      } else {
        navigate(data.path);
      }
    },
    [location, navigate],
  );

  useWebviewListener(
    "focusEdit",
    async () => {
      await ideMessenger.request("edit/addCurrentSelection", undefined);
      await dispatch(enterEdit({ editorContent: mainEditor?.getJSON() }));
      mainEditor?.commands.focus();
    },
    [ideMessenger, mainEditor],
  );

  useWebviewListener(
    "setCodeToEdit",
    async (payload) => {
      dispatch(
        setCodeToEdit({
          codeToEdit: payload,
        }),
      );
    },
    [],
  );

  useWebviewListener(
    "exitEditMode",
    async () => {
      await dispatch(exitEdit({}));
    },
    [],
  );

  useEffect(() => {
    const handleKeyDown = (event: any) => {
      if (isMetaEquivalentKeyPressed(event) && event.code === "KeyC") {
        const selection = window.getSelection()?.toString();
        if (selection) {
          setTimeout(() => {
            void navigator.clipboard.writeText(selection);
          }, 100);
        }
      }
    };

    window.addEventListener("keydown", handleKeyDown);

    return () => {
      window.removeEventListener("keydown", handleKeyDown);
    };
  }, []);

  return (
    <LocalStorageProvider>
      <AuthProvider>
        <LayoutTopDiv $fill={isHome}>
          <OSRContextMenu />
          <div
            style={{
              // `stable both-edges` reserves a scrollbar gutter on both sides.
              // The chat view never scrolls as a page any more (the message list
              // scrolls on its own), so keeping it would draw two ~15px bands of
              // the parent background down the left and right edges.
              scrollbarGutter: isHome ? undefined : "stable both-edges",
              // The chat view must have a definite height so its inner
              // `grid-template-rows: 1fr auto` gives the message list a
              // scrollable area and keeps the composer pinned to the bottom.
              // Without this the 1fr row collapses to content height and the
              // whole page scrolls instead.
              height: isHome ? "100%" : undefined,
              minHeight: isHome ? 0 : "100%",
              minWidth: 0,
              overflow: isHome ? "hidden" : undefined,
              display: "grid",
              gridTemplateRows: isHome ? "minmax(0, 1fr) auto" : "1fr auto",
            }}
          >
            <TextDialog
              showDialog={showDialog}
              onEnter={() => {
                dispatch(setShowDialog(false));
              }}
              onClose={() => {
                dispatch(setShowDialog(false));
              }}
              message={dialogMessage}
            />

            <GridDiv $fill={isHome}>
              {isHome && isAgentWindowSurface() ? (
                <AgentWindowShell>
                  <Outlet />
                </AgentWindowShell>
              ) : (
                <Outlet />
              )}
              {/* The fatal error for chat is shown below input */}
              {!isHome && <FatalErrorIndicator />}
            </GridDiv>
          </div>
          <div style={{ fontSize: fontSize(-4) }} id="tooltip-portal-div" />
        </LayoutTopDiv>
      </AuthProvider>
    </LocalStorageProvider>
  );
};

export default Layout;
