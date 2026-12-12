// Register QX routes before the upstream RouterProvider mounts. Keep all pinned
// upstream imports here/in qx-admin-pages.js; see docs/admin-navigation.md.
import { n as router } from './assets/router-aZWjwYfd.js';
import { n as createRoute, t as createRootRouteWithContext } from './assets/route-CC6ptPdG.js';
import { AuthenticatedLayout, AccountLayout, SettingsLayout, RateRedirect, RatePage, SecurityPage, EmailPage } from './qx-admin-pages.js';

const authenticated = router.routesById['/_authenticated'];
const settings = router.routesById['/_authenticated/settings'];
const account = router.routesById['/_authenticated/account'];
const trade = router.routesById['/cashier/$trade_id/'];
const tradeComponent = trade.options.component;
trade.update({ component: (await import('./qx-cashier-rates.js')).withRateCredit(trade, tradeComponent) });
authenticated.update({ component: AuthenticatedLayout });
settings.update({ component: SettingsLayout });
router.routesById['/_authenticated/settings/notifications'].update({ component: EmailPage });
router.routesById['/_authenticated/settings/pay'].update({ component: RatePage });
account.update({ component: AccountLayout });
settings.addChildren([...settings.children, createRoute({
  getParentRoute: () => settings, path: 'verified-rates', component: RateRedirect,
})]);
account.addChildren([...account.children, createRoute({
  getParentRoute: () => account, path: 'security', component: SecurityPage,
})]);

// Router.update rebuilds route lookup tables only for a new routeTree identity.
// Reuse every existing child and guard, and reparent them through the public API.
const oldRoot = router.routeTree;
const root = createRootRouteWithContext()(oldRoot.options);
root.addChildren(oldRoot.children.map(route => route.update({ getParentRoute: () => root })));
router.update({ routeTree: root });
await import('./assets/index-DMvm0YrM.js');
