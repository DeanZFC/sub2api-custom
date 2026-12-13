# Layout Components

Vue 3 layout components for the Sub2API frontend, built with Composition API, TypeScript, and TailwindCSS.

## Components

### 1. AppLayout.vue

Main application layout with a sticky navigation bar and a route heading.

**Usage:**

```vue
<template>
  <AppLayout>
    <!-- Your page content here -->
    <h1>Dashboard</h1>
    <p>Welcome to your dashboard!</p>
  </AppLayout>
</template>

<script setup lang="ts">
import { AppLayout } from '@/components/layout'
</script>
```

**Features:**

- The default slot holds the page content.
- The optional `contained` prop lets panels manage their own scrolling.
- `--console-content-height` tracks the space available for tables and embedded content.

### 2. AppSidebar.vue

Renders the brand, horizontal navigation and a slot for header actions.
The current route and the signed-in role determine which workspace is active.
For shared custom routes, `useAdminWorkspace` checks the visibility of the menu item.

- Admins see Dashboard, Users, Groups and Accounts in the management workspace.
- Personal navigation includes Dashboard, API Keys, Usage and Channel Status.
- Feature flags and simple mode filter links before the component selects primary entries.
- More groups the remaining links. Opening a page closes the menu.

### 3. AppHeader.vue

Includes AppSidebar, account controls and a page heading derived from route metadata.
Only administrators see the link between `/admin/dashboard` and `/dashboard`.
The router and server retain responsibility for access control.

### 4. AuthLayout.vue

Simple centered layout for authentication pages (login/register).

**Usage:**

```vue
<template>
  <AuthLayout>
    <!-- Login/Register form content -->
    <h2 class="mb-6 text-2xl font-bold">Login</h2>

    <form @submit.prevent="handleLogin">
      <!-- Form fields -->
    </form>

    <!-- Optional footer slot -->
    <template #footer>
      <p>
        Don't have an account?
        <router-link to="/register" class="text-indigo-600 hover:underline"> Sign up </router-link>
      </p>
    </template>
  </AuthLayout>
</template>

<script setup lang="ts">
import { AuthLayout } from '@/components/layout'

function handleLogin() {
  // Login logic
}
</script>
```

**Features:**

- Centered card container
- Gradient background
- Logo/brand at top
- Main content slot
- Optional footer slot for links
- Fully responsive

---

## Route Configuration

To set page titles in the header, add meta to your routes:

```typescript
// router/index.ts
const routes = [
  {
    path: '/dashboard',
    component: DashboardView,
    meta: { title: 'Dashboard' }
  },
  {
    path: '/api-keys',
    component: ApiKeysView,
    meta: { title: 'API Keys' }
  }
  // ...
]
```

---

## Store Dependencies

These components use the following Pinia stores:

- **useAuthStore**: For user authentication state, role checking, and logout
- **useAppStore** supplies branding, public settings and navigation scroll position.

Make sure these stores are properly initialized in your app.

---

## Styling

All components use TailwindCSS utility classes. Make sure your `tailwind.config.js` includes the component paths:

```js
module.exports = {
  content: ['./index.html', './src/**/*.{vue,js,ts,jsx,tsx}']
  // ...
}
```

---

## Mobile Responsiveness

Below 1024px the primary navigation moves to its own row. Small screens use
stacked icons and labels, a compact workspace link and a two-column More menu.
Personal balance, documentation and model links are in the avatar menu on narrow screens.
