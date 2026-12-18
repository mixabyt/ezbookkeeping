<template>
    <main-page-layout nav-items-class="my-3">
        <template #nav-items>
            <div class="mx-3 mb-2">
                <span class="text-body-medium">{{ tt('assets.refreshInterval') }}</span>
                <div class="text-body-large text-truncate mt-1">{{ settings ? formatInterval(settings.refreshIntervalMinutes) : '—' }}</div>
                <span class="text-body-medium">{{ tt('assets.lastRefresh') }}</span>
                <div class="text-body-large text-truncate mt-1">{{ settings ? formatTime(settings.lastRefreshTime) : '—' }}</div>
            </div>
        </template>

        <template #content>
            <v-row class="match-height">
                <v-col cols="12">
                    <v-card min-height="680">
                        <template #title>
                            <div class="title-and-toolbar d-flex align-center">
                                <span>{{ tt('assets.title') }}</span>
                                <v-btn class="ms-3" color="default" variant="outlined"
                                       :disabled="loading || submitting || !enabled" @click="openAdd">{{ tt('Add') }}</v-btn>
                                <v-btn class="ms-3" color="primary" variant="tonal" :prepend-icon="mdiRefresh"
                                       :disabled="loading || submitting || !enabled || !assets.length"
                                       :loading="refreshing" @click="refreshPrices">{{ tt('assets.refreshNow') }}</v-btn>
                                <v-spacer />
                                <display-currency-switch density="comfortable" />
                            </div>
                        </template>

                        <v-card-text v-if="!enabled">
                            <v-alert type="info" variant="tonal">{{ tt('assets.notEnabled') }}</v-alert>
                        </v-card-text>

                        <v-card-text v-else>
                            <v-alert class="mb-4" type="warning" variant="tonal" v-if="settings && !settings.stockPricesConfigured">{{ tt('assets.stockPricesNotConfigured') }}</v-alert>

                            <v-skeleton-loader type="table-row@4" :loading="true" v-if="loading && !assets.length"></v-skeleton-loader>

                            <v-alert type="info" variant="tonal" v-else-if="!assets.length">{{ tt('assets.empty') }}</v-alert>

                            <v-table class="table-striped" density="comfortable" v-else>
                                <thead>
                                <tr>
                                    <th>{{ tt('assets.symbol') }}</th>
                                    <th>{{ tt('Name') }}</th>
                                    <th>{{ tt('Type') }}</th>
                                    <th>{{ tt('assets.providerId') }}</th>
                                    <th class="text-right">{{ tt('assets.decimals') }}</th>
                                    <th class="text-right">{{ tt('assets.priceUsd') }}</th>
                                    <th class="text-right">{{ tt('assets.unitValue', { currency: displayCurrency }) }}</th>
                                    <th>{{ tt('assets.priceUpdated') }}</th>
                                    <th></th>
                                </tr>
                                </thead>
                                <tbody>
                                <tr :key="asset.symbol" v-for="asset in assets">
                                    <td class="font-weight-bold">{{ asset.symbol }}</td>
                                    <td>{{ asset.name }}</td>
                                    <td>{{ typeName(asset.type) }}</td>
                                    <td><code>{{ asset.providerId }}</code></td>
                                    <td class="text-right">{{ asset.decimals }}</td>
                                    <td class="text-right">{{ formatPriceUsd(asset) }}</td>
                                    <td class="text-right">{{ formatUnitValue(asset) }}</td>
                                    <td>
                                        <span>{{ formatTime(asset.priceUpdatedTime) }}</span>
                                        <v-icon class="ms-1" color="warning" size="18" :icon="mdiAlertOutline" v-if="asset.lastError">
                                        </v-icon>
                                        <v-tooltip activator="parent" v-if="asset.lastError">{{ asset.lastError }}</v-tooltip>
                                    </td>
                                    <td class="text-right text-no-wrap">
                                        <v-btn density="comfortable" variant="text" color="default" :icon="true"
                                               :aria-label="tt('Edit')" :disabled="submitting" @click="openEdit(asset)">
                                            <v-icon :icon="mdiPencilOutline" size="20" />
                                            <v-tooltip activator="parent">{{ tt('Edit') }}</v-tooltip>
                                        </v-btn>
                                        <v-btn density="comfortable" variant="text" color="error" :icon="true"
                                               :aria-label="tt('Delete')" :disabled="submitting || asset.inUse" @click="remove(asset)">
                                            <v-icon :icon="mdiDeleteOutline" size="20" />
                                            <v-tooltip activator="parent">{{ asset.inUse ? tt('assets.inUseCannotDelete') : tt('Delete') }}</v-tooltip>
                                        </v-btn>
                                    </td>
                                </tr>
                                </tbody>
                            </v-table>

                            <v-row class="mt-6">
                                <v-col cols="12" md="4">
                                    <v-select density="comfortable" :label="tt('assets.refreshInterval')"
                                              :items="refreshIntervals" item-title="name" item-value="value"
                                              :disabled="submitting || !settings"
                                              :model-value="settings ? settings.refreshIntervalMinutes : null"
                                              @update:model-value="saveInterval" />
                                </v-col>
                            </v-row>

                            <v-alert class="mt-2" type="info" variant="tonal">
                                <div class="text-title-small font-weight-bold mb-1">{{ tt('assets.howTo.title') }}</div>
                                <ol class="ms-4">
                                    <li>{{ tt('assets.howTo.step1') }}</li>
                                    <li>{{ tt('assets.howTo.step2') }}</li>
                                    <li>{{ tt('assets.howTo.step3') }}</li>
                                    <li>{{ tt('assets.howTo.step4') }}</li>
                                </ol>
                            </v-alert>
                        </v-card-text>
                    </v-card>
                </v-col>
            </v-row>

            <v-dialog width="560" v-model="showDialog">
                <v-card class="pa-2 pa-sm-4 pa-md-4">
                    <template #title>
                        <h4 class="text-h4">{{ form.isNew ? tt('assets.add') : tt('assets.edit') }}</h4>
                    </template>
                    <v-card-text>
                        <v-row>
                            <v-col cols="12" md="6">
                                <v-select :label="tt('Type')" :items="assetTypes" item-title="name" item-value="value"
                                          :disabled="!form.isNew || submitting"
                                          v-model="form.type" @update:model-value="onTypeChanged" />
                            </v-col>
                            <v-col cols="12" v-if="form.isNew">
                                <v-autocomplete :label="tt('assets.search')" :placeholder="form.type === 'stock' ? tt('assets.searchStockPlaceholder') : tt('assets.searchCryptoPlaceholder')"
                                                :items="searchResults" item-title="symbol" :item-value="searchItemKey" return-object no-filter clearable
                                                :loading="searching" :disabled="submitting"
                                                :no-data-text="searchQuery.trim().length < ASSET_SEARCH_MIN_LENGTH ? tt('assets.searchHint') : (searchError || (searching ? tt('assets.searching') : tt('No results')))"
                                                :prepend-inner-icon="mdiMagnify"
                                                :model-value="null"
                                                @update:search="searchAssets"
                                                @update:model-value="pickSearchResult">
                                    <template #item="{ props: itemProps, item }">
                                        <v-list-item v-bind="itemProps" :title="`${item.symbol} — ${item.name}`" :subtitle="describeSearchResult(item)"
                                                     :disabled="isSearchResultAdded(item)" />
                                    </template>
                                </v-autocomplete>
                            </v-col>
                            <v-col cols="12" md="6">
                                <v-text-field :label="tt('assets.symbol')" :placeholder="form.type === 'stock' ? 'AAPL' : 'BTC'"
                                              :disabled="!form.isNew || submitting" :hint="tt('assets.symbolHint')" persistent-hint
                                              v-model="form.symbol" @update:model-value="onSymbolChanged" />
                            </v-col>
                            <v-col cols="12">
                                <v-text-field :label="tt('assets.providerId')" :placeholder="form.type === 'stock' ? 'AAPL' : 'bitcoin'"
                                              :disabled="submitting" :hint="providerIdHint(form.type)" persistent-hint
                                              v-model="form.providerId" @update:model-value="form.providerIdTouched = true" />
                            </v-col>
                            <v-col cols="12" md="8">
                                <v-text-field :label="tt('Name')" :disabled="submitting" v-model="form.name" />
                            </v-col>
                            <v-col cols="12" md="4">
                                <v-text-field type="number" :min="ASSET_MIN_DECIMALS" :max="ASSET_MAX_DECIMALS"
                                              :label="tt('assets.decimals')" :disabled="submitting || (!form.isNew && editingInUse)"
                                              :hint="!form.isNew && editingInUse ? tt('assets.decimalsLocked') : tt('assets.decimalsHint')" persistent-hint
                                              v-model.number="form.decimals" />
                            </v-col>
                        </v-row>
                    </v-card-text>
                    <v-card-text>
                        <div class="w-100 d-flex justify-center flex-wrap mt-sm-1 mt-md-2 gap-4">
                            <v-btn :disabled="submitting || !canSave" :loading="submitting" @click="save">{{ tt('Save') }}</v-btn>
                            <v-btn color="secondary" variant="tonal" :disabled="submitting" @click="showDialog = false">{{ tt('Cancel') }}</v-btn>
                        </div>
                    </v-card-text>
                </v-card>
            </v-dialog>

            <confirm-dialog ref="confirmDialog"/>
            <snack-bar ref="snackbar" />
        </template>
    </main-page-layout>
</template>

<script setup lang="ts">
// fork: assets (crypto, stocks) usable as account currencies
import MainPageLayout from '@/components/desktop/MainPageLayout.vue';
import ConfirmDialog from '@/components/desktop/ConfirmDialog.vue';
import SnackBar from '@/components/desktop/SnackBar.vue';
import DisplayCurrencySwitch from '@/components/desktop/DisplayCurrencySwitch.vue';

import { ref, computed, useTemplateRef } from 'vue';

import { useI18n } from '@/locales/helpers.ts';
import {
    useAssetsPageBase,
    useAssetSearch,
    newAssetForm,
    assetFormFrom,
    suggestProviderId,
    applySearchResult,
    toCreateRequest,
    ASSET_SEARCH_MIN_LENGTH
} from '@/views/base/assets/AssetsPageBase.ts';
import { useAssetsStore } from '@/stores/assets.ts';

import type { AssetType } from '@/lib/assets.ts';
import { type AssetInfoResponse, type AssetSearchResultItem, ASSET_DEFAULT_DECIMALS, ASSET_MIN_DECIMALS, ASSET_MAX_DECIMALS } from '@/models/assets.ts';

import {
    mdiRefresh,
    mdiPencilOutline,
    mdiDeleteOutline,
    mdiAlertOutline,
    mdiMagnify
} from '@mdi/js';

type ConfirmDialogType = InstanceType<typeof ConfirmDialog>;
type SnackBarType = InstanceType<typeof SnackBar>;

const { tt } = useI18n();
const {
    loading,
    submitting,
    enabled,
    assets,
    settings,
    displayCurrency,
    assetTypes,
    refreshIntervals,
    formatInterval,
    typeName,
    formatTime,
    formatPriceUsd,
    formatUnitValue,
    providerIdHint,
    load
} = useAssetsPageBase();

const assetsStore = useAssetsStore();

const confirmDialog = useTemplateRef<ConfirmDialogType>('confirmDialog');
const snackbar = useTemplateRef<SnackBarType>('snackbar');

const showDialog = ref<boolean>(false);
const refreshing = ref<boolean>(false);
const editingInUse = ref<boolean>(false);
const form = ref(newAssetForm());

const {
    query: searchQuery,
    results: searchResults,
    searching,
    error: searchError,
    isAdded: isSearchResultAdded,
    describe: describeSearchResult,
    search: searchAssets,
    clear: clearSearch
} = useAssetSearch(() => form.value.type);

function searchItemKey(item: AssetSearchResultItem): string {
    return `${item.symbol}|${item.providerId}`;
}

function pickSearchResult(item: AssetSearchResultItem | null): void {
    if (item && !isSearchResultAdded(item)) {
        applySearchResult(form.value, item);
    }
}

const canSave = computed<boolean>(() => {
    const decimals = Number(form.value.decimals);
    return !!form.value.symbol.trim() && !!form.value.providerId.trim() &&
        Number.isInteger(decimals) && decimals >= ASSET_MIN_DECIMALS && decimals <= ASSET_MAX_DECIMALS;
});

function showError(error: unknown): void {
    snackbar.value?.showError(error as { message: string });
}

function openAdd(): void {
    clearSearch();
    form.value = newAssetForm();
    editingInUse.value = false;
    showDialog.value = true;
}

function openEdit(asset: AssetInfoResponse): void {
    form.value = assetFormFrom(asset);
    editingInUse.value = asset.inUse;
    showDialog.value = true;
}

function onTypeChanged(type: AssetType): void {
    clearSearch();
    form.value.decimals = ASSET_DEFAULT_DECIMALS[type];
    suggestProviderId(form.value);
}

function onSymbolChanged(): void {
    suggestProviderId(form.value);
}

function save(): void {
    const request = toCreateRequest(form.value);
    submitting.value = true;

    const promise: Promise<unknown> = form.value.isNew
        ? assetsStore.addAsset(request)
        : assetsStore.modifyAsset({ symbol: request.symbol, providerId: request.providerId, name: request.name, decimals: request.decimals });

    promise.then(() => {
        submitting.value = false;
        showDialog.value = false;
        snackbar.value?.showMessage('assets.saved');
    }).catch(error => {
        submitting.value = false;
        showError(error);
    });
}

function remove(asset: AssetInfoResponse): void {
    confirmDialog.value?.open('assets.deleteQuestion', { symbol: asset.symbol }).then(() => {
        submitting.value = true;

        assetsStore.deleteAsset(asset.symbol).then(() => {
            submitting.value = false;
            snackbar.value?.showMessage('assets.deleted');
        }).catch(error => {
            submitting.value = false;
            showError(error);
        });
    });
}

function refreshPrices(): void {
    refreshing.value = true;

    assetsStore.refreshPrices().then(() => {
        refreshing.value = false;
        snackbar.value?.showMessage('assets.pricesRefreshed');
    }).catch(error => {
        refreshing.value = false;
        showError(error);
    });
}

function saveInterval(minutes: number | null): void {
    if (!minutes || (settings.value && settings.value.refreshIntervalMinutes === minutes)) {
        return;
    }

    submitting.value = true;

    assetsStore.updateRefreshInterval(minutes).then(() => {
        submitting.value = false;
        snackbar.value?.showMessage('assets.saved');
    }).catch(error => {
        submitting.value = false;
        showError(error);
    });
}

load().catch(showError);
</script>
