import {publicApi,showDeveloperTools} from './production';

test('production hides developer actions and checks the public minimum version',()=>{
 expect(showDeveloperTools('https://fe3dr.com/bff/api/v1')).toBe(false);
 expect(showDeveloperTools('https://vendors.fe3dr.com/api/v1')).toBe(false);
 expect(showDeveloperTools('http://localhost:8000/api/v1')).toBe(true);
 expect(showDeveloperTools('')).toBe(false);
 expect(publicApi('https://fe3dr.com/bff/api/v1')).toBe('https://fe3dr.com/api/v1');
 expect(publicApi('http://localhost:8000/api/v1')).toBe('http://localhost:8000/api/v1');
});
