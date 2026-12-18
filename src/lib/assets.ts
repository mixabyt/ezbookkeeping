// Fork: assets (crypto, stocks) used as account currencies.
//
// Ledger amounts are integers: hundredths for fiat, 10^-decimals of the asset for an asset
// (e.g. satoshi-like units for BTC with 8 decimals). This registry tells every place that reads
// or writes amounts how many decimals a currency has. It is kept in localStorage so amounts are
// right on the first render, before the asset list is loaded from the server.

import { shallowRef } from 'vue';

import { DEFAULT_DECIMAL_NUMBER_COUNT } from '@/consts/numeral.ts';

export type AssetType = 'crypto' | 'stock';

export interface AssetCurrencyInfo {
    readonly symbol: string;
    readonly type: AssetType;
    readonly name: string;
    readonly decimals: number;
}

const assetCurrenciesLocalStorageKey = 'ebk_app_asset_currencies';

function loadFromLocalStorage(): Record<string, AssetCurrencyInfo> {
    try {
        const data = typeof localStorage !== 'undefined' ? localStorage.getItem(assetCurrenciesLocalStorageKey) : null;
        const list = data ? JSON.parse(data) as AssetCurrencyInfo[] : [];
        return toRegistry(list);
    } catch {
        return {};
    }
}

function toRegistry(list: AssetCurrencyInfo[]): Record<string, AssetCurrencyInfo> {
    const registry: Record<string, AssetCurrencyInfo> = {};

    for (const item of list) {
        if (item && item.symbol && Number.isInteger(item.decimals) && item.decimals >= DEFAULT_DECIMAL_NUMBER_COUNT) {
            registry[item.symbol] = item;
        }
    }

    return registry;
}

// reactive, so formatted amounts re-render when the registry arrives
const assetCurrencies = shallowRef<Record<string, AssetCurrencyInfo>>(loadFromLocalStorage());

export function setAssetCurrencies(list: AssetCurrencyInfo[]): void {
    assetCurrencies.value = toRegistry(list);

    try {
        localStorage.setItem(assetCurrenciesLocalStorageKey, JSON.stringify(Object.values(assetCurrencies.value)));
    } catch {
        // storage full or disabled: the registry still works for this session
    }
}

export function clearAssetCurrencies(): void {
    assetCurrencies.value = {};

    try {
        localStorage.removeItem(assetCurrenciesLocalStorageKey);
    } catch {
        // ignore
    }
}

export function getAllAssetCurrencies(): AssetCurrencyInfo[] {
    return Object.values(assetCurrencies.value).sort((a, b) => a.symbol.localeCompare(b.symbol));
}

export function getAssetCurrency(currencyCode?: string): AssetCurrencyInfo | undefined {
    if (!currencyCode) {
        return undefined;
    }

    return assetCurrencies.value[currencyCode];
}

export function isAssetCurrency(currencyCode?: string): boolean {
    return !!getAssetCurrency(currencyCode);
}

// number of decimals of stored amounts: 2 for fiat, the asset decimals for an asset
export function getAmountDecimals(currencyCode?: string): number {
    const asset = getAssetCurrency(currencyCode);
    return asset ? asset.decimals : DEFAULT_DECIMAL_NUMBER_COUNT;
}

// how many times the stored amount of the currency is bigger than a stored fiat amount of the same value
export function getAmountScale(currencyCode?: string): number {
    return 10 ** (getAmountDecimals(currencyCode) - DEFAULT_DECIMAL_NUMBER_COUNT);
}

// how old cached exchange rates may get while there are assets (their prices move all day,
// unlike daily fiat rates); set from the server refresh interval
let assetRatesMaxAgeSeconds = 15 * 60;

export function setAssetRatesMaxAgeMinutes(minutes: number): void {
    if (Number.isFinite(minutes) && minutes > 0) {
        assetRatesMaxAgeSeconds = minutes * 60;
    }
}

export function getAssetRatesMaxAgeSeconds(): number {
    return assetRatesMaxAgeSeconds;
}

// whether cached exchange rates fetched at cachedUnixTime are too old because of asset prices
export function isAssetRatesStale(cachedUnixTime: number | undefined, nowUnixTime: number): boolean {
    if (Object.keys(assetCurrencies.value).length < 1) {
        return false;
    }

    return !cachedUnixTime || nowUnixTime - cachedUnixTime >= assetRatesMaxAgeSeconds;
}
