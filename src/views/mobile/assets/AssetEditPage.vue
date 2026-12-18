<template>
    <f7-page>
        <f7-navbar>
            <f7-nav-left :back-link="tt('Back')"></f7-nav-left>
            <f7-nav-title :title="form.isNew ? tt('assets.add') : tt('assets.edit')"></f7-nav-title>
            <f7-nav-right>
                <f7-link :class="{ 'disabled': submitting || !canSave }" @click="save">{{ tt('Save') }}</f7-link>
            </f7-nav-right>
        </f7-navbar>

        <f7-list strong inset dividers class="margin-vertical">
            <f7-list-item :title="tt('Type')" :after="typeName(form.type)" link="#" v-if="form.isNew"
                          @click="showTypeSheet = true"></f7-list-item>
            <f7-list-item :title="tt('Type')" :after="typeName(form.type)" v-else></f7-list-item>
        </f7-list>

        <template v-if="form.isNew"><!-- search at the price provider -->
            <f7-list strong inset dividers class="margin-vertical-half">
                <f7-list-input type="text" clear-button autocomplete="off"
                               :label="tt('assets.search')"
                               :placeholder="form.type === 'stock' ? tt('assets.searchStockPlaceholder') : tt('assets.searchCryptoPlaceholder')"
                               :info="searchError || (searching ? tt('assets.searching') : tt('assets.searchHint'))"
                               :value="searchQuery"
                               @input="searchAssets($event.target.value)"
                               @input:clear="clearSearch"></f7-list-input>
            </f7-list>
            <f7-list strong inset dividers media-list class="margin-vertical-half" v-if="searchResults.length">
                <f7-list-item link="#" no-chevron :key="`${item.symbol}|${item.providerId}`"
                              :title="item.symbol" :subtitle="item.name" :text="describeSearchResult(item)"
                              :class="{ 'disabled': isSearchResultAdded(item) }"
                              @click="pickSearchResult(item)"
                              v-for="item in searchResults"></f7-list-item>
            </f7-list>
        </template>

        <f7-list strong inset dividers class="margin-vertical">
            <f7-list-input type="text" autocapitalize="characters" clear-button
                           :label="tt('assets.symbol')" :placeholder="form.type === 'stock' ? 'AAPL' : 'BTC'"
                           :info="tt('assets.symbolHint')" :disabled="!form.isNew"
                           v-model:value="form.symbol" @input="onSymbolChanged"></f7-list-input>
            <f7-list-input type="text" clear-button
                           :label="tt('assets.providerId')" :placeholder="form.type === 'stock' ? 'AAPL' : 'bitcoin'"
                           :info="providerIdHint(form.type)"
                           v-model:value="form.providerId" @input="form.providerIdTouched = true"></f7-list-input>
            <f7-list-input type="text" clear-button :label="tt('Name')" v-model:value="form.name"></f7-list-input>
            <f7-list-input type="number" :min="ASSET_MIN_DECIMALS" :max="ASSET_MAX_DECIMALS"
                           :label="tt('assets.decimals')" :disabled="!form.isNew && inUse"
                           :info="!form.isNew && inUse ? tt('assets.decimalsLocked') : tt('assets.decimalsHint')"
                           :value="form.decimals" @input="form.decimals = Number($event.target.value)"></f7-list-input>
        </f7-list>

        <f7-list strong inset class="margin-vertical" v-if="!form.isNew">
            <f7-list-button color="red" :class="{ 'disabled': submitting || inUse }" @click="remove">
                {{ inUse ? tt('assets.inUseCannotDelete') : tt('Delete') }}
            </f7-list-button>
        </f7-list>

        <f7-actions close-by-outside-click close-on-escape :opened="showTypeSheet" @actions:closed="showTypeSheet = false">
            <f7-actions-group>
                <f7-actions-button :key="type.value" @click="setType(type.value)" v-for="type in assetTypes">{{ type.name }}</f7-actions-button>
            </f7-actions-group>
            <f7-actions-group>
                <f7-actions-button bold close>{{ tt('Cancel') }}</f7-actions-button>
            </f7-actions-group>
        </f7-actions>
    </f7-page>
</template>

<script setup lang="ts">
// fork: add or edit an asset
import { ref, computed } from 'vue';
import type { Router } from 'framework7/types';

import { useI18n } from '@/locales/helpers.ts';
import { useI18nUIComponents, showLoading, hideLoading } from '@/lib/ui/mobile.ts';
import {
    useAssetsPageBase,
    useAssetSearch,
    newAssetForm,
    assetFormFrom,
    suggestProviderId,
    applySearchResult,
    toCreateRequest
} from '@/views/base/assets/AssetsPageBase.ts';
import { useAssetsStore } from '@/stores/assets.ts';

import type { AssetType } from '@/lib/assets.ts';
import { type AssetSearchResultItem, ASSET_DEFAULT_DECIMALS, ASSET_MIN_DECIMALS, ASSET_MAX_DECIMALS } from '@/models/assets.ts';

const props = defineProps<{
    f7route: Router.Route;
    f7router: Router.Router;
}>();

const { tt } = useI18n();
const { showToast, showConfirm } = useI18nUIComponents();
const { assetTypes, typeName, providerIdHint } = useAssetsPageBase();

const assetsStore = useAssetsStore();

const submitting = ref<boolean>(false);
const showTypeSheet = ref<boolean>(false);
const form = ref(newAssetForm());
const inUse = ref<boolean>(false);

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

function pickSearchResult(item: AssetSearchResultItem): void {
    if (isSearchResultAdded(item)) {
        return;
    }

    applySearchResult(form.value, item);
    clearSearch();
}

const canSave = computed<boolean>(() => {
    const decimals = Number(form.value.decimals);
    return !!form.value.symbol.trim() && !!form.value.providerId.trim() &&
        Number.isInteger(decimals) && decimals >= ASSET_MIN_DECIMALS && decimals <= ASSET_MAX_DECIMALS;
});

function handleError(error: { processed?: boolean, message?: string }): void {
    if (!error.processed) {
        showToast(error.message || String(error));
    }
}

function setType(type: AssetType): void {
    clearSearch();
    form.value.type = type;
    form.value.decimals = ASSET_DEFAULT_DECIMALS[type];
    suggestProviderId(form.value);
    showTypeSheet.value = false;
}

function onSymbolChanged(): void {
    suggestProviderId(form.value);
}

function save(): void {
    const request = toCreateRequest(form.value);
    submitting.value = true;
    showLoading();

    const promise: Promise<unknown> = form.value.isNew
        ? assetsStore.addAsset(request)
        : assetsStore.modifyAsset({ symbol: request.symbol, providerId: request.providerId, name: request.name, decimals: request.decimals });

    promise.then(() => {
        submitting.value = false;
        hideLoading();
        showToast('assets.saved');
        props.f7router.back();
    }).catch(error => {
        submitting.value = false;
        hideLoading();
        handleError(error);
    });
}

function remove(): void {
    showConfirm(tt('assets.deleteQuestion', { symbol: form.value.symbol }), () => {
        submitting.value = true;
        showLoading();

        assetsStore.deleteAsset(form.value.symbol).then(() => {
            submitting.value = false;
            hideLoading();
            showToast('assets.deleted');
            props.f7router.back();
        }).catch(error => {
            submitting.value = false;
            hideLoading();
            handleError(error);
        });
    });
}

const symbol = props.f7route.query['symbol'];

if (symbol) {
    const asset = assetsStore.assets.find(item => item.symbol === symbol);

    if (asset) {
        form.value = assetFormFrom(asset);
        inUse.value = asset.inUse;
    }
}
</script>
