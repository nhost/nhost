/**
 * This file is auto-generated. Do not edit manually.
 */

import type { ChainFunction, FetchResponse } from "../fetch";
import { createEnhancedFetch, FetchError } from "../fetch";

/**
 * Ticket to verify or revoke.
 @property ticket (`string`) - Ticket identifier.*/
export interface TicketRequest {
  /**
   * Ticket identifier.
   */
  ticket: string,
};

/**
 * Parameters for the verifyTicket method.
    @property ticket (string) - Ticket to verify.
  */
export interface VerifyTicketParams {
  /**
   * Ticket to verify.
  
   */
  ticket: string;
}
/**
 * Parameters for the confirmTicket method.
    @property locale? (string) - Language for the confirmation email.
  */
export interface ConfirmTicketParams {
  /**
   * Language for the confirmation email.
  
   */
  locale?: string;
}


export interface Client {
  baseURL: string;

  /** Add a middleware function to the fetch chain
   * @param chainFunction - The middleware function to add
   */
  pushChainFunction(chainFunction: ChainFunction): void;
    /**
     Redirect after verifying the ticket.

     As this method is a redirect, it returns a URL string instead of a Promise
     */
  verifyTicketURL(
    params: VerifyTicketParams,
    options?: RequestInit,
  ): string;

    /**
     Verify the ticket without redirecting.

     This method may return different T based on the response code:
     - 204: void
     */
  confirmTicket(
    body: TicketRequest,
    params?: ConfirmTicketParams,
    options?: RequestInit,
  ): Promise<FetchResponse<void>>;

    /**
     Revoke a ticket.

     This method may return different T based on the response code:
     - 204: void
     */
  revokeTicket(
    body: TicketRequest,
    options?: RequestInit,
  ): Promise<FetchResponse<void>>;
};


export const createAPIClient = (
  baseURL: string,
  chainFunctions: ChainFunction[] = [],
): Client => {
  let fetch = createEnhancedFetch(chainFunctions);

  const pushChainFunction = (chainFunction: ChainFunction) => {
    chainFunctions.push(chainFunction);
    fetch = createEnhancedFetch(chainFunctions);
  };
    const  verifyTicketURL = (
    params: VerifyTicketParams,
  ): string => {
  const encodedParameters =
    params &&
    Object.entries(params)
      .flatMap(([key, value]) => {
        if (value === null || value === undefined) {
          return []
        }
        // Default handling (scalars or explode: false)
        const stringValue = Array.isArray(value)
          ? value.join(',')
          : typeof value === 'object' && value !== null
          ? JSON.stringify(value)
          : String(value)
        return [`${key}=${encodeURIComponent(stringValue)}`]
      })
      .join('&')

    const url =
     encodedParameters
        ? `${ baseURL }/verify?${encodedParameters}`
        : `${ baseURL }/verify`;
    return url;
  };

    const  confirmTicket = async (
    body: TicketRequest,
    params?: ConfirmTicketParams,
    options?: RequestInit,
  ): Promise<FetchResponse<void>> => {
  const encodedParameters =
    params &&
    Object.entries(params)
      .flatMap(([key, value]) => {
        if (value === null || value === undefined) {
          return []
        }
        // Default handling (scalars or explode: false)
        const stringValue = Array.isArray(value)
          ? value.join(',')
          : typeof value === 'object' && value !== null
          ? JSON.stringify(value)
          : String(value)
        return [`${key}=${encodeURIComponent(stringValue)}`]
      })
      .join('&')

    const url =
     encodedParameters
        ? `${ baseURL }/verify?${encodedParameters}`
        : `${ baseURL }/verify`;
    const res = await fetch(url, {
      ...options,
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        ...options?.headers,
      },
      body: JSON.stringify(body),
    });

    if (res.status >= 300) {
      const responseBody = [412].includes(res.status) ? null : await res.text();
      const payload: unknown = responseBody ? JSON.parse(responseBody) : {};
      throw new FetchError(payload, res.status, res.headers);
    }
    
    const payload: undefined = undefined;
    

    return {
      body: payload,
      status: res.status,
      headers: res.headers,
    } as FetchResponse<void>;

  };

    const  revokeTicket = async (
    body: TicketRequest,
    options?: RequestInit,
  ): Promise<FetchResponse<void>> => {
    const url = `${ baseURL }/revoke`;
    const headers: Record<string, string> = { "content-type": "application/json" };
    new Headers(options?.headers).forEach((value, name) => {
      headers[name] = value;
    });
    const res = await fetch(url, {
      ...options,
      method: "POST",
      headers,
      body: JSON.stringify(body),
    });

    if (res.status >= 300) {
      const responseBody = [412].includes(res.status) ? null : await res.text();
      const payload: unknown = responseBody ? JSON.parse(responseBody) : {};
      throw new FetchError(payload, res.status, res.headers);
    }
    
    const payload: undefined = undefined;
    

    return {
      body: payload,
      status: res.status,
      headers: res.headers,
    } as FetchResponse<void>;

  };


  return {
    baseURL,
    pushChainFunction,
      verifyTicketURL,
      confirmTicket,
      revokeTicket,
  };
};
