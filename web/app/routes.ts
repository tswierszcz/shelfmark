import { type RouteConfig, index, route } from "@react-router/dev/routes";

export default [
  index("routes/home.tsx"),
  route("login", "routes/login.tsx"),
  route("access-request", "routes/access-request.tsx"),
  route("dashboard", "routes/dashboard.tsx"),
  route("public-catalog", "routes/public-catalog.tsx"),
  route("catalog", "routes/catalog.tsx"),
  route("users", "routes/users.tsx"),
  route("organization", "routes/organization.tsx"),
  route("dependency-track", "routes/dependency-track.tsx"),
  route("redundancy", "routes/redundancy.tsx"),
  ...(import.meta.env.DEV
    ? [route("dev/kitchen-sink-redundancy", "routes/dev.kitchen-sink-redundancy.tsx")]
    : []),
] satisfies RouteConfig;
