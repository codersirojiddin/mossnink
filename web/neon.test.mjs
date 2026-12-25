import test from 'node:test'
import assert from 'node:assert/strict'
import {createAuthClient} from '../static/neon.js'

// This exercises the bundled SDK against a simulated Neon endpoint without
// contacting an outside service or using a real account.
test('Neon SDK exposes the access token from the session response',async t=>{
  const originalFetch=globalThis.fetch
  t.after(()=>{globalThis.fetch=originalFetch})
  globalThis.fetch=async url=>{
    assert.equal(new URL(url).pathname,'/neondb/auth/get-session')
    const body={
      user:{email:'reader@example.test',id:'sample',name:'Reader'},
      session:{token:'mock-session',expiresAt:new Date(Date.now()+600000).toISOString()}
    }
    return Response.json(body,{headers:{'set-auth-jwt':'mock-access-token'}})
  }
  const client=createAuthClient('https://auth.example.test/neondb/auth')
  const {data}=await client.getSession()
  assert.equal(data.user.id,'sample')
  assert.equal(data.session.token,'mock-access-token')
})

test('Password recovery and verification call the Neon email OTP API',async t=>{
  const calls=[]
  const originalFetch=globalThis.fetch
  t.after(()=>{globalThis.fetch=originalFetch})
  globalThis.fetch=async(url,init)=>{
    calls.push([new URL(url).pathname,init.method,JSON.parse(init.body)])
    return Response.json({success:true})
  }
  const auth=createAuthClient('https://auth.example.test/neondb/auth')
  const email='test@example.invalid',otp='000000',password='example-only'
  await auth.emailOtp.requestPasswordReset({email})
  await auth.emailOtp.resetPassword({email,otp,password})
  await auth.emailOtp.sendVerificationOtp({email,type:'email-verification'})
  await auth.emailOtp.verifyEmail({email,otp})
  assert.deepEqual(calls,[
    ['/neondb/auth/email-otp/request-password-reset','POST',{email}],
    ['/neondb/auth/email-otp/reset-password','POST',{email,otp,password}],
    ['/neondb/auth/email-otp/send-verification-otp','POST',{email,type:'email-verification'}],
    ['/neondb/auth/email-otp/verify-email','POST',{email,otp}]
  ])
})

