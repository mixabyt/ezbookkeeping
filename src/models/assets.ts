// fork: assets (crypto, stocks) usable as account currencies
import type { AssetType } from '@/lib/assets.ts';

export interface AssetInfoResponse {
    readonly symbol: string;
    readonly type: AssetType;
    readonly providerId: string;
    readonly name: string;
    readonly decimals: number;
    readonly priceUsd: string;
    readonly priceUpdatedTime: number;
    readonly lastError: string;
    readonly inUse: boolean;
}

export interface AssetSettingsResponse {
    readonly refreshIntervalMinutes: number;
    readonly lastRefreshTime: number;
    readonly stockPricesConfigured: boolean;
}

export interface AssetListResponse {
    readonly assets: AssetInfoResponse[];
    readonly settings: AssetSettingsResponse;
}

export interface AssetSearchResultItem {
    readonly symbol: string;
    readonly type: AssetType;
    readonly providerId: string;
    readonly name: string;
    readonly rank?: number;
    readonly kind?: string;
}

export interface AssetCreateRequest {
    readonly symbol: string;
    readonly type: AssetType;
    readonly providerId: string;
    readonly name: string;
    readonly decimals: number;
}

export interface AssetModifyRequest {
    readonly symbol: string;
    readonly providerId: string;
    readonly name: string;
    readonly decimals: number;
}

export interface AssetDeleteRequest {
    readonly symbol: string;
}

export interface AssetSettingsUpdateRequest {
    readonly refreshIntervalMinutes: number;
}

export const ASSET_DEFAULT_DECIMALS: Record<AssetType, number> = {
    crypto: 8,
    stock: 4
};

export const ASSET_MIN_DECIMALS = 2;
export const ASSET_MAX_DECIMALS = 8;
export const ASSET_MIN_REFRESH_INTERVAL_MINUTES = 5;
export const ASSET_MAX_REFRESH_INTERVAL_MINUTES = 1440;
