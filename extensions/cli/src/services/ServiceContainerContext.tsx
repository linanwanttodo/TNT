import { serviceContainer as defaultContainer } from "@tnt/engine/services/index.js";
import { ServiceContainer } from "@tnt/engine/services/ServiceContainer.js";
import React, { createContext, useContext } from "react";

const ServiceContainerContext =
  createContext<ServiceContainer>(defaultContainer);

export function ServiceContainerProvider({
  children,
  container = defaultContainer,
}: {
  children: React.ReactNode;
  container?: ServiceContainer;
}) {
  return (
    <ServiceContainerContext.Provider value={container}>
      {children}
    </ServiceContainerContext.Provider>
  );
}

export function useServiceContainer() {
  return useContext(ServiceContainerContext);
}
