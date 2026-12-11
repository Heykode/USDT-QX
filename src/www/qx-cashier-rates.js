import { t as react } from './assets/react-CO2uhaBc.js';
import { a as api, h as useQueryClient } from './assets/auth-store-uaDKRR4l.js';
import { h as unwrap } from './assets/checkout-model-CU56hvYm.js';

const { createElement: h, Fragment, useEffect, useState } = react();
const endpoint = '/pay/checkout-counter-resp/{trade_id}';
const credit = (url, label) => h('a', {
  href: url, target: '_blank', rel: 'noopener noreferrer', className: 'underline',
}, label);

export function withRateCredit(trade, UpstreamTrade) {
  return function TradeWithCredit() {
    const { trade_id } = trade.useParams();
    const params = { params: { path: { trade_id } } };
    // Share the existing checkout query; a source credit never fetches a price.
    const query = api.useQuery('get', endpoint, params, { retry: false });
    const client = useQueryClient();
    const [selection, setSelection] = useState(null);
    useEffect(() => client.getMutationCache().subscribe(({ mutation, action }) => {
      if (action?.type !== 'success' || mutation?.options.mutationKey?.[1] !== '/pay/switch-network') return;
      const result = unwrap(mutation.state.data);
      if (result?.trade_id === trade_id) {
        // Selecting a chain can complete the existing placeholder without navigation.
        setSelection(result);
      }
    }), [client, trade_id]);
    const order = selection?.trade_id === trade_id ? selection : unwrap(query.data);
    return h(Fragment, null, h(UpstreamTrade), order?.rate_source_profile === 'free'
      ? h('small', { className: 'flex flex-wrap justify-center gap-2 py-2 text-muted-foreground' },
        credit('https://coinxview.com/', 'Data: CoinXview'),
        order.currency?.toUpperCase() === 'CNY' && credit('https://www.exchangerate-api.com/', 'Rates by Exchange Rate API'))
      : null);
  };
}
