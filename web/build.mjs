import {build} from 'esbuild'
import {readFile, writeFile, copyFile, mkdir} from 'node:fs/promises'

const base = 'node_modules/@phosphor-icons/core/'
const names = ('magnifying-glass moon-stars sun bookmark bookmarks bookmark-simple bookmark-simple-fill squares-four squares-four-fill rows list-bullets arrow-right arrow-left arrow-up arrow-up-right caret-down caret-right list x heart coffee check plus sign-out pencil-simple pencil-line pencil-simple-line trash tray image image-square text-b text-italic text-h-two quotes link link-simple upload-simple eye eye-slash user-circle google-logo warning-circle clock sliders-horizontal funnel-simple rss-simple floppy-disk file-text').split(' ')
const symbols = await Promise.all(names.map(async name=>{
  const style = name.endsWith('-fill')?'fill':'regular'
  const source = await readFile(base+'assets/'+style+'/'+name+'.svg','utf8')
  return source.replace('<svg ', '<symbol id="'+name+'" ').replace('</svg>','</symbol>')
}))
await writeFile('static/icons.svg','<svg xmlns="http://www.w3.org/2000/svg">'+symbols.join('\n')+'</svg>')
await copyFile(base+'LICENSE','static/phosphor-license.txt')
await mkdir('static/fonts',{recursive:true})
for (const [font,axis,style] of [['dm-sans','wght','normal'],['fraunces','full','normal'],['fraunces','full','italic'],['lora','wght','normal'],['lora','wght','italic']]) {
  const root='node_modules/@fontsource-variable/'+font+'/'
  await copyFile(root+'files/'+font+'-latin-'+axis+'-'+style+'.woff2','static/fonts/'+font+'-'+style+'.woff2')
  await copyFile(root+'LICENSE','static/fonts/'+font+'-license.txt')
}
await build({entryPoints:['web/neon.js'],outfile:'static/neon.js',bundle:true,format:'esm',define:{'process.env':'{}','process.env.NODE_ENV':'"production"'},minify:true,target:'es2022',legalComments:'linked'})

