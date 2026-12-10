// fork: bank sync (monobank webhook) store
import { ref, computed } from 'vue';
import { defineStore } from 'pinia';

import type { ApiResponsePromise } from '@/lib/services.ts';
import services from '@/lib/services.ts';
import logger from '@/lib/logger.ts';
import { isBankSyncEnabled } from '@/lib/server_settings.ts';

import type {
    BankSyncSettingsResponse,
    BankSyncMappingMode,
    BankSyncPendingResponse,
    BankSyncPendingCountResponse,
    BankSyncSkipResponse,
    BankSyncQueuedResponse,
    BankSyncMccRuleInfoResponse,
    BankSyncMccRuleCreateRequest,
    BankSyncMccRuleModifyRequest,
    BankSyncMerchantRuleInfoResponse,
    BankSyncMerchantRuleCreateRequest,
    BankSyncMerchantRuleModifyRequest,
    BankSyncAccountMappingInfoResponse,
    BankSyncAccountMappingSaveRequest
} from '@/models/bank_sync.ts';

// call wraps a request the same way other stores do: a failed request rejects with the
// server error (shown translated by snackbar) or with a generic message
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
            logger.error('bank sync request failed', error);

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

export const useBankSyncStore = defineStore('bankSync', () => {
    const enabled = computed<boolean>(() => isBankSyncEnabled());
    const pendingCount = ref<BankSyncPendingCountResponse>({ waitingMapping: 0, needsReview: 0, failed: 0 });
    const totalPendingCount = computed<number>(() => pendingCount.value.waitingMapping + pendingCount.value.needsReview + pendingCount.value.failed);

    function loadPendingCount(): Promise<BankSyncPendingCountResponse> {
        if (!enabled.value) {
            return Promise.resolve(pendingCount.value);
        }

        return services.getBankSyncPendingCount().then(response => {
            if (response.data && response.data.success && response.data.result) {
                pendingCount.value = response.data.result;
            }

            return pendingCount.value;
        }).catch(error => {
            // only for the menu badge, never bother user with it
            logger.warn('failed to load bank sync pending count', error);
            return pendingCount.value;
        });
    }

    function loadPending(): Promise<BankSyncPendingResponse> {
        return call(services.getBankSyncPending(), 'Unable to retrieve bank transactions').then(pending => {
            loadPendingCount(); // keep the menu badge in step with what the page shows
            return pending;
        });
    }

    function loadSettings(): Promise<BankSyncSettingsResponse> {
        return call(services.getBankSyncSettings(), 'Unable to retrieve bank sync settings');
    }

    function updateMappingMode(mappingMode: BankSyncMappingMode): Promise<BankSyncSettingsResponse> {
        return call(services.updateBankSyncSettings({ mappingMode }), 'Unable to save bank sync settings');
    }

    function registerMonoWebhook(token: string): Promise<BankSyncSettingsResponse> {
        return call(services.registerBankSyncMonoWebhook({ token }), 'Unable to register webhook in Monobank');
    }

    function confirmJob(id: string, categoryId: string): Promise<boolean> {
        return call(services.confirmBankSyncJob({ id, categoryId }), 'Unable to confirm bank transaction');
    }

    function skipJobs(ids: string[]): Promise<BankSyncSkipResponse> {
        return call(services.skipBankSyncJobs({ ids }), 'Unable to delete bank transactions');
    }

    function retryJobs(ids: string[]): Promise<BankSyncQueuedResponse> {
        return call(services.retryBankSyncJobs({ ids }), 'Unable to retry bank transactions');
    }

    function loadMccRules(): Promise<BankSyncMccRuleInfoResponse[]> {
        return call(services.getBankSyncMccRules(), 'Unable to retrieve MCC rules');
    }

    function addMccRule(req: BankSyncMccRuleCreateRequest): Promise<BankSyncQueuedResponse> {
        return call(services.addBankSyncMccRule(req), 'Unable to add MCC rule');
    }

    function modifyMccRule(req: BankSyncMccRuleModifyRequest): Promise<BankSyncQueuedResponse> {
        return call(services.modifyBankSyncMccRule(req), 'Unable to save MCC rule');
    }

    function loadMerchantRules(): Promise<BankSyncMerchantRuleInfoResponse[]> {
        return call(services.getBankSyncMerchantRules(), 'Unable to retrieve merchant rules');
    }

    function addMerchantRule(req: BankSyncMerchantRuleCreateRequest): Promise<BankSyncQueuedResponse> {
        return call(services.addBankSyncMerchantRule(req), 'Unable to add merchant rule');
    }

    function modifyMerchantRule(req: BankSyncMerchantRuleModifyRequest): Promise<BankSyncMerchantRuleInfoResponse> {
        return call(services.modifyBankSyncMerchantRule(req), 'Unable to save merchant rule');
    }

    function loadAccountMappings(): Promise<BankSyncAccountMappingInfoResponse[]> {
        return call(services.getBankSyncAccountMappings(), 'Unable to retrieve bank account mappings');
    }

    function saveAccountMapping(req: BankSyncAccountMappingSaveRequest): Promise<BankSyncQueuedResponse> {
        return call(services.saveBankSyncAccountMapping(req), 'Unable to save bank account mapping');
    }

    return {
        // states
        pendingCount,
        // computed states
        enabled,
        totalPendingCount,
        // functions
        loadPendingCount,
        loadPending,
        loadSettings,
        updateMappingMode,
        registerMonoWebhook,
        confirmJob,
        skipJobs,
        retryJobs,
        loadMccRules,
        addMccRule,
        modifyMccRule,
        loadMerchantRules,
        addMerchantRule,
        modifyMerchantRule,
        loadAccountMappings,
        saveAccountMapping
    };
});
