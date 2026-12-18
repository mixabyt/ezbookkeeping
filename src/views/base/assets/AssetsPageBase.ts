// fork: shared logic of asset pages (desktop and mobile)
import { ref, computed } from 'vue';

import { useI18n } from '@/locales/helpers.ts';

import { useAssetsStore } from '@/stores/assets.ts';
import { useExchangeRatesStore } from '@/stores/exchangeRates.ts';
import { useDisplayCurrencyStore } from '@/stores/displayCurrency.ts';

import type { AssetType } from '@/lib/assets.ts';
import type { AssetInfoResponse, AssetCreateRequest } from '@/models/assets.ts';
import { ASSET_DEFAULT_DECIMALS } from '@/models/assets.ts';

import { parseBigDecimal } from '@/lib/numeral.ts';
import { parseDateTimeFromUnixTime } from '@/lib/datetime.ts';

const PRICE_CURRENCY = 'USD';

// coingecko ids of popular coins, so the usual ones need no lookup
const KNOWN_COINGECKO_IDS: Record<string, string> = {
    BTC: 'bitcoin',
    ETH: 'ethereum',
    BNB: 'binancecoin',
    SOL: 'solana',
    USDT: 'tether',
    USDC: 'usd-coin',
    XRP: 'ripple',
    ADA: 'cardano',
    DOGE: 'dogecoin',
    TON: 'the-open-network',
    TRX: 'tron',
    DOT: 'polkadot',
    LTC: 'litecoin'
};

export const ASSET_REFRESH_INTERVALS: number[] = [5, 10, 15, 30, 60, 120, 240, 720, 1440];

export interface AssetForm {
    isNew: boolean;
    symbol: string;
    type: AssetType;
    providerId: string;
    name: string;
    decimals: number;
    providerIdTouched: boolean;
}

export function newAssetForm(type: AssetType = 'crypto'): AssetForm {
    return { isNew: true, symbol: '', type, providerId: '', name: '', decimals: ASSET_DEFAULT_DECIMALS[type], providerIdTouched: false };
}

export function assetFormFrom(asset: AssetInfoResponse): AssetForm {
    return { isNew: false, symbol: asset.symbol, type: asset.type, providerId: asset.providerId, name: asset.name, decimals: asset.decimals, providerIdTouched: true };
}

// fills provider id from the symbol until the user types one
export function suggestProviderId(form: AssetForm): void {
    if (!form.isNew || form.providerIdTouched) {
        return;
    }

    const symbol = form.symbol.trim().toUpperCase();
    form.providerId = form.type === 'crypto' ? (KNOWN_COINGECKO_IDS[symbol] || '') : symbol;
}

export function toCreateRequest(form: AssetForm): AssetCreateRequest {
    return {
        symbol: form.symbol.trim().toUpperCase(),
        type: form.type,
        providerId: form.providerId.trim(),
        name: form.name.trim(),
        decimals: Number(form.decimals)
    };
}

export function useAssetsPageBase() {
    const {
        tt,
        formatAmountToLocalizedNumeralsWithCurrency,
        formatDateTimeToLongDateTime
    } = useI18n();

    const assetsStore = useAssetsStore();
    const exchangeRatesStore = useExchangeRatesStore();
    const displayCurrencyStore = useDisplayCurrencyStore();

    const loading = ref<boolean>(true);
    const submitting = ref<boolean>(false);

    const enabled = computed<boolean>(() => assetsStore.enabled);
    const assets = computed<AssetInfoResponse[]>(() => assetsStore.assets);
    const settings = computed(() => assetsStore.settings);
    const displayCurrency = computed<string>(() => displayCurrencyStore.currency);

    const assetTypes = computed(() => [
        { value: 'crypto' as AssetType, name: tt('assets.type.crypto') },
        { value: 'stock' as AssetType, name: tt('assets.type.stock') }
    ]);

    const refreshIntervals = computed(() => ASSET_REFRESH_INTERVALS.map(minutes => ({
        value: minutes,
        name: formatInterval(minutes)
    })));

    function formatInterval(minutes: number): string {
        if (minutes % 60 === 0) {
            return tt('assets.intervalHours', { count: minutes / 60 });
        }

        return tt('assets.intervalMinutes', { count: minutes });
    }

    function typeName(type: AssetType): string {
        return type === 'stock' ? tt('assets.type.stock') : tt('assets.type.crypto');
    }

    function formatTime(unixTime: number): string {
        if (!unixTime) {
            return '—';
        }

        return formatDateTimeToLongDateTime(parseDateTimeFromUnixTime(unixTime));
    }

    function formatPriceUsd(asset: AssetInfoResponse): string {
        if (!asset.priceUsd) {
            return '—';
        }

        return formatAmountToLocalizedNumeralsWithCurrency(parseBigDecimal(asset.priceUsd).multiply(100).truncate(), PRICE_CURRENCY);
    }

    // value of one unit of the asset in the display currency, through the same rates as account totals
    function formatUnitValue(asset: AssetInfoResponse): string {
        if (!asset.priceUsd) {
            return '—';
        }

        const oneUnit = parseBigDecimal(10).pow(asset.decimals);
        const value = exchangeRatesStore.getExchangedAmount(oneUnit, asset.symbol, displayCurrency.value);

        if (!value) {
            return '—';
        }

        return formatAmountToLocalizedNumeralsWithCurrency(value.truncate(), displayCurrency.value);
    }

    function providerIdHint(type: AssetType): string {
        return type === 'stock' ? tt('assets.providerIdStockHint') : tt('assets.providerIdCryptoHint');
    }

    function load(): Promise<void> {
        loading.value = true;

        return assetsStore.loadAssets().then(() => {
            loading.value = false;
        }).catch(error => {
            loading.value = false;
            throw error;
        });
    }

    return {
        // states
        loading,
        submitting,
        // computed states
        enabled,
        assets,
        settings,
        displayCurrency,
        assetTypes,
        refreshIntervals,
        // functions
        formatInterval,
        typeName,
        formatTime,
        formatPriceUsd,
        formatUnitValue,
        providerIdHint,
        load
    };
}
