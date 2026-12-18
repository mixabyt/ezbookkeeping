// fork: assets (crypto, stocks) usable as account currencies
import { ref, computed } from 'vue';
import { defineStore } from 'pinia';

import { useExchangeRatesStore } from './exchangeRates.ts';

import type { ApiResponsePromise } from '@/lib/services.ts';
import services from '@/lib/services.ts';
import logger from '@/lib/logger.ts';
import { isAssetsEnabled } from '@/lib/server_settings.ts';
import { isUserLogined, isUserUnlocked } from '@/lib/userstate.ts';
import { setAssetCurrencies, setAssetRatesMaxAgeMinutes, getAllAssetCurrencies } from '@/lib/assets.ts';

import type {
    AssetInfoResponse,
    AssetListResponse,
    AssetSettingsResponse,
    AssetCreateRequest,
    AssetModifyRequest,
    AssetSearchResultItem
} from '@/models/assets.ts';
import type { AssetType } from '@/lib/assets.ts';

// how often an open app checks whether asset rates are stale (no request unless they are)
const RATES_CHECK_INTERVAL_MS = 60 * 1000;

function call<T>(request: ApiResponsePromise<T>, failedMessage: string): Promise<T> {
    return new Promise((resolve, reject) => {
        request.then(response => {
            const data = response.data;

            if (!data || !data.success || data.result === undefined || data.result === null) {
                reject({ message: failedMessage });
                return;
            }

            resolve(data.result);
        }).catch(error => {
            logger.error('assets request failed', error);

            if (error.response && error.response.data && error.response.data.errorMessage) {
                reject({ error: error.response.data });
            } else if (!error.processed) {
                reject({ message: failedMessage });
            } else {
                reject(error);
            }
        });
    });
}

export const useAssetsStore = defineStore('assets', () => {
    const enabled = computed<boolean>(() => isAssetsEnabled());
    const assets = ref<AssetInfoResponse[]>([]);
    const settings = ref<AssetSettingsResponse | null>(null);
    let ratesCheckTimer: ReturnType<typeof setInterval> | null = null;

    function applyList(list: AssetListResponse): AssetListResponse {
        const previousSymbols = getAllAssetCurrencies().map(asset => `${asset.symbol}:${asset.decimals}`).join(',');

        assets.value = list.assets;
        settings.value = list.settings;
        setAssetCurrencies(list.assets.map(asset => ({
            symbol: asset.symbol,
            type: asset.type,
            name: asset.name,
            decimals: asset.decimals
        })));
        setAssetRatesMaxAgeMinutes(list.settings.refreshIntervalMinutes);

        const currentSymbols = getAllAssetCurrencies().map(asset => `${asset.symbol}:${asset.decimals}`).join(',');

        if (previousSymbols !== currentSymbols) {
            // a new asset has no rate in the cached rates yet
            refreshRates(true);
        }

        return list;
    }

    function refreshRates(force: boolean): void {
        if (!isUserLogined() || !isUserUnlocked()) {
            return;
        }

        useExchangeRatesStore().getLatestExchangeRates({ silent: true, force }).catch(error => {
            if (!error || !error.isUpToDate) {
                logger.warn('failed to refresh exchange rates for assets', error);
            }
        });
    }

    // loads the registry of asset decimals (needed to show asset accounts) and starts the timer
    // that keeps asset rates fresh; called on every app start, login and unlock
    function initialize(): void {
        loadAssets().catch(() => {
            // logged inside; the registry from localStorage is used meanwhile
        });

        if (!ratesCheckTimer) {
            ratesCheckTimer = setInterval(() => {
                if (getAllAssetCurrencies().length > 0) {
                    refreshRates(false);
                }
            }, RATES_CHECK_INTERVAL_MS);
        }
    }

    function loadAssets(): Promise<AssetListResponse> {
        return call(services.getAssets({ ignoreError: true }), 'Unable to retrieve assets').then(applyList);
    }

    function searchAssets(type: AssetType, query: string): Promise<AssetSearchResultItem[]> {
        return call(services.searchAssets({ type, query }), 'Unable to search assets');
    }

    function addAsset(req: AssetCreateRequest): Promise<AssetInfoResponse> {
        return call(services.addAsset(req), 'Unable to add asset').then(asset => {
            return loadAssets().then(() => asset);
        });
    }

    function modifyAsset(req: AssetModifyRequest): Promise<AssetInfoResponse> {
        return call(services.modifyAsset(req), 'Unable to save asset').then(asset => {
            return loadAssets().then(() => {
                refreshRates(true);
                return asset;
            });
        });
    }

    function deleteAsset(symbol: string): Promise<boolean> {
        return call(services.deleteAsset({ symbol }), 'Unable to delete asset').then(result => {
            return loadAssets().then(() => result);
        });
    }

    function updateRefreshInterval(minutes: number): Promise<AssetSettingsResponse> {
        return call(services.updateAssetSettings({ refreshIntervalMinutes: minutes }), 'Unable to save settings').then(result => {
            settings.value = result;
            setAssetRatesMaxAgeMinutes(result.refreshIntervalMinutes);
            return result;
        });
    }

    function refreshPrices(): Promise<AssetListResponse> {
        return call(services.refreshAssetPrices(), 'Unable to refresh prices').then(list => {
            applyList(list);
            refreshRates(true);
            return list;
        });
    }

    return {
        // states
        enabled,
        assets,
        settings,
        // functions
        initialize,
        loadAssets,
        searchAssets,
        addAsset,
        modifyAsset,
        deleteAsset,
        updateRefreshInterval,
        refreshPrices
    };
});
